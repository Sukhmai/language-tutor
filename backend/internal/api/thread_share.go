package api

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	practicev1 "github.com/sukhmai/language-tutor/internal/gen/practice/v1"
	textv1 "github.com/sukhmai/language-tutor/internal/gen/text/v1"
	threadv1 "github.com/sukhmai/language-tutor/internal/gen/thread/v1"
	"github.com/sukhmai/language-tutor/internal/gen/thread/v1/threadv1connect"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/videopractice"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

// SharePreviewHandler serves the read-only view of a shared lesson to anyone
// holding an active link, with or without a session. The share resolves to the
// owner's text; every read below goes through the same queries the owner's
// reader uses, scoped to that owner, and returns source material only.
type SharePreviewHandler struct {
	pool  *pgxpool.Pool
	media media.Store
}

var _ threadv1connect.SharePreviewServiceHandler = (*SharePreviewHandler)(nil)

type sharedLesson struct {
	title, language, target, source, url string
	textID, owner                        pgtype.UUID
}

func (h *SharePreviewHandler) resolve(ctx context.Context, shareID string) (*sharedLesson, error) {
	id, err := apiutil.ParseUUID(shareID)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("share not found"))
	}
	var l sharedLesson
	err = h.pool.QueryRow(ctx, `SELECT COALESCE(th.title, 'Shared lesson'), th.language, th.target_language,
		t.source, COALESCE(t.url, ''), t.id, th.user_id
		FROM thread_shares s JOIN threads th ON th.id = s.thread_id
		JOIN texts t ON t.thread_id = th.id AND t.source = 'youtube'
		WHERE s.id = $1 AND s.revoked_at IS NULL AND t.analyzed_at IS NOT NULL
		ORDER BY t.created_at LIMIT 1`, id).Scan(&l.title, &l.language, &l.target, &l.source, &l.url, &l.textID, &l.owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("share not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return &l, nil
}

func (h *SharePreviewHandler) PreviewShare(ctx context.Context, req *connect.Request[threadv1.PreviewShareRequest]) (*connect.Response[threadv1.PreviewShareResponse], error) {
	l, err := h.resolve(ctx, req.Msg.ShareId)
	if err != nil {
		return nil, err
	}
	videoID, err := youtube.ExtractVideoID(l.url)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	q := db.New(h.pool)
	row, err := q.GetText(ctx, db.GetTextParams{ID: l.textID, UserID: l.owner})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	tokens, err := q.GetTextTokens(ctx, l.textID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	sentences, err := q.GetTextSentenceTranslations(ctx, l.textID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	legacy, err := (&TextHandler{db: q}).legacyAlignedTextIDs(ctx, []*db.Text{row})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	text := textRowToProto(row, tokens, sentences, legacy[row.ID])
	// The reader addresses audio and timing by this id; it is not the
	// owner's text id, which a link holder has no business knowing.
	text.Id = "share-" + req.Msg.ShareId
	// Same shape the owner's reader gets from SuggestExcerpts, built from the
	// stored plan as the welcome lesson does: the practice RPC needs a user.
	excerptRows, err := q.ListVideoExcerpts(ctx, l.textID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	excerpts := &practicev1.SuggestExcerptsResponse{}
	for _, c := range videopractice.FromRows(excerptRows) {
		excerpts.Suggestions = append(excerpts.Suggestions, excerptProto(c))
	}
	return connect.NewResponse(&threadv1.PreviewShareResponse{
		Title: l.title, Language: l.language, TargetLanguage: l.target, Source: l.source,
		VideoId: videoID, Text: text, Excerpts: excerpts,
	}), nil
}

func (h *SharePreviewHandler) GetSharePreviewTiming(ctx context.Context, req *connect.Request[threadv1.GetSharePreviewTimingRequest]) (*connect.Response[threadv1.GetSharePreviewTimingResponse], error) {
	l, err := h.resolve(ctx, req.Msg.ShareId)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(h.pool).GetTextTranscriptTiming(ctx, db.GetTextTranscriptTimingParams{ID: l.textID, UserID: l.owner})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	timings := make([]*textv1.TranscriptTiming, 0, len(rows))
	for _, r := range rows {
		timings = append(timings, &textv1.TranscriptTiming{Position: r.Position, StartMillis: r.StartMillis, EndMillis: r.EndMillis})
	}
	return connect.NewResponse(&threadv1.GetSharePreviewTimingResponse{Timings: timings}), nil
}

func (h *SharePreviewHandler) GetSharePreviewAudioPlayback(ctx context.Context, req *connect.Request[threadv1.GetSharePreviewAudioPlaybackRequest]) (*connect.Response[threadv1.GetSharePreviewAudioPlaybackResponse], error) {
	if h.media == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("audio playback is not configured"))
	}
	if req.Msg.TokenStart < 0 || req.Msg.TokenEnd < req.Msg.TokenStart {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a valid token range is required"))
	}
	l, err := h.resolve(ctx, req.Msg.ShareId)
	if err != nil {
		return nil, err
	}
	res, err := audioPlayback(ctx, db.New(h.pool), h.media, l.textID, l.owner, req.Msg.TokenStart, req.Msg.TokenEnd)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&threadv1.GetSharePreviewAudioPlaybackResponse{Playback: res.Msg}), nil
}

func (h *ThreadHandler) CreateShare(ctx context.Context, req *connect.Request[threadv1.CreateShareRequest]) (*connect.Response[threadv1.CreateShareResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := apiutil.ParseUUID(req.Msg.ThreadId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid thread_id"))
	}
	var shareID pgtype.UUID
	var language string
	err = h.pool.QueryRow(ctx, `INSERT INTO thread_shares (thread_id, user_id)
		SELECT th.id, th.user_id FROM threads th JOIN texts t ON t.thread_id = th.id
		WHERE th.id = $1 AND th.user_id = $2 AND th.kind = 'text' AND t.source = 'youtube'
		AND t.analyzed_at IS NOT NULL
		ON CONFLICT (thread_id) WHERE revoked_at IS NULL DO UPDATE SET thread_id = EXCLUDED.thread_id
		RETURNING id, (SELECT language FROM threads WHERE id = thread_shares.thread_id)`, id, user).Scan(&shareID, &language)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("lesson is not ready to share"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.CaptureOnce(user.String(), "thread shared", shareID.String(), map[string]any{"thread_id": id.String(), "language": language, "source": "youtube"})
	return connect.NewResponse(&threadv1.CreateShareResponse{ShareId: shareID.String()}), nil
}

func (h *ThreadHandler) RevokeShare(ctx context.Context, req *connect.Request[threadv1.RevokeShareRequest]) (*connect.Response[threadv1.RevokeShareResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := apiutil.ParseUUID(req.Msg.ThreadId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid thread_id"))
	}
	var shareID pgtype.UUID
	var language string
	err = h.pool.QueryRow(ctx, `UPDATE thread_shares SET revoked_at = NOW()
		WHERE thread_id = $1 AND user_id = $2 AND revoked_at IS NULL
		RETURNING id, (SELECT language FROM threads WHERE id = thread_shares.thread_id)`, id, user).Scan(&shareID, &language)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err == nil {
		h.analytics.CaptureOnce(user.String(), "thread share revoked", shareID.String(), map[string]any{"thread_id": id.String(), "language": language, "source": "youtube"})
	}
	return connect.NewResponse(&threadv1.RevokeShareResponse{}), nil
}

func (h *ThreadHandler) ImportShare(ctx context.Context, req *connect.Request[threadv1.ImportShareRequest]) (*connect.Response[threadv1.ImportShareResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := apiutil.ParseUUID(req.Msg.ShareId)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("share not found"))
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	var sourceThread, sourceText, owner pgtype.UUID
	var language, target, title string
	err = tx.QueryRow(ctx, `SELECT th.id, t.id, th.user_id, th.language, th.target_language, COALESCE(th.title, 'Shared lesson')
		FROM thread_shares s JOIN threads th ON th.id = s.thread_id
		JOIN texts t ON t.thread_id = th.id AND t.source = 'youtube'
		WHERE s.id = $1 AND s.revoked_at IS NULL AND t.analyzed_at IS NOT NULL
		ORDER BY t.created_at LIMIT 1 FOR UPDATE OF s`, id).Scan(&sourceThread, &sourceText, &owner, &language, &target, &title)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("share not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if owner == user {
		return connect.NewResponse(&threadv1.ImportShareResponse{ThreadId: sourceThread.String()}), nil
	}
	var existing pgtype.UUID
	err = tx.QueryRow(ctx, `SELECT thread_id FROM thread_share_imports WHERE share_id = $1 AND user_id = $2`, id, user).Scan(&existing)
	if err == nil {
		return connect.NewResponse(&threadv1.ImportShareResponse{ThreadId: existing.String()}), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	var threadID, textID pgtype.UUID
	err = tx.QueryRow(ctx, `INSERT INTO threads (user_id, kind, language, target_language, parent_thread_id, title)
		VALUES ($1, 'text', $2, $3, $4, $5) RETURNING id`, user, language, target, sourceThread, title).Scan(&threadID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	err = tx.QueryRow(ctx, `INSERT INTO texts (user_id, thread_id, content, language, target_language, source, url,
		analyzed_at, translated_at, transcript_downloaded_at, transcript_formatted_at, transcript_source,
		transcript_provider, transcript_model, audio_downloaded_at, transcribed_at, audio_aligned_at, excerpts_planned_at)
		SELECT $1, $2, content, language, target_language, source, url,
		analyzed_at, translated_at, transcript_downloaded_at, transcript_formatted_at, transcript_source,
		transcript_provider, transcript_model, audio_downloaded_at, transcribed_at, audio_aligned_at, excerpts_planned_at
		FROM texts WHERE id = $3 RETURNING id`, user, threadID, sourceText).Scan(&textID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	// Clone source annotations and media references. User activity (saved words,
	// practice sets, recordings and Ask messages) is never copied.
	steps := []string{
		`INSERT INTO text_tokens (text_id, position, surface, lemma, pos, tense, mood, person, number, frequency, frequency_rank, translation, alt_translations, lexeme_id, lexeme_sense_id, start_offset, end_offset)
		 SELECT $1, position, surface, lemma, pos, tense, mood, person, number, frequency, frequency_rank, translation, alt_translations, lexeme_id, lexeme_sense_id, start_offset, end_offset FROM text_tokens WHERE text_id = $2`,
		`INSERT INTO text_sentence_translations (text_id, position, source_start_offset, source_end_offset, token_start, token_end, source_text, translation, chunks)
		 SELECT $1, position, source_start_offset, source_end_offset, token_start, token_end, source_text, translation, chunks FROM text_sentence_translations WHERE text_id = $2`,
		`INSERT INTO text_audio_tracks (text_id, audio_asset_id, kind, language, waveform_peaks, waveform_peak_hz)
		 SELECT $1, audio_asset_id, kind, language, waveform_peaks, waveform_peak_hz FROM text_audio_tracks WHERE text_id = $2`,
		`INSERT INTO audio_transcript_words (track_id, position, surface, start_millis, end_millis, confidence, speaker)
		 SELECT dest.id, w.position, w.surface, w.start_millis, w.end_millis, w.confidence, w.speaker
		 FROM audio_transcript_words w JOIN text_audio_tracks src ON src.id = w.track_id
		 JOIN text_audio_tracks dest ON dest.text_id = $1 AND dest.kind = src.kind WHERE src.text_id = $2`,
		`INSERT INTO text_token_audio_timings (track_id, text_token_id, start_millis, end_millis, confidence)
		 SELECT desttrack.id, desttok.id, tm.start_millis, tm.end_millis, tm.confidence
		 FROM text_token_audio_timings tm JOIN text_audio_tracks srctrack ON srctrack.id = tm.track_id
		 JOIN text_tokens srctok ON srctok.id = tm.text_token_id
		 JOIN text_audio_tracks desttrack ON desttrack.text_id = $1 AND desttrack.kind = srctrack.kind
		 JOIN text_tokens desttok ON desttok.text_id = $1 AND desttok.position = srctok.position
		 WHERE srctok.text_id = $2`,
		`INSERT INTO text_transcript_turns (text_id, position, speaker, start_millis, end_millis, confidence, content)
		 SELECT $1, position, speaker, start_millis, end_millis, confidence, content FROM text_transcript_turns WHERE text_id = $2`,
		`INSERT INTO video_excerpts (text_id, token_start, token_end, start_millis, end_millis, has_audio, text, translation, score)
		 SELECT $1, token_start, token_end, start_millis, end_millis, has_audio, text, translation, score FROM video_excerpts WHERE text_id = $2`,
	}
	for _, query := range steps {
		if _, err := tx.Exec(ctx, query, textID, sourceText); err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("copy lesson: %w", err))
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO thread_share_imports (share_id, user_id, thread_id) VALUES ($1, $2, $3)`, id, user, threadID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.CaptureOnce(user.String(), "thread imported", threadID.String(), map[string]any{
		"thread_id": threadID.String(), "language": language, "target_language": target, "source": "youtube",
	})
	return connect.NewResponse(&threadv1.ImportShareResponse{ThreadId: threadID.String()}), nil
}
