package api

import (
	"context"
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	textv1 "github.com/sukhmai/language-tutor/internal/gen/text/v1"
	"github.com/sukhmai/language-tutor/internal/gen/text/v1/textv1connect"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/text"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

const defaultPageSize = 20

const defaultLanguage = "es"

const defaultTargetLanguage = "en"

type TextHandler struct {
	db         *db.Queries
	jobsClient *asynq.Client
	media      media.Store
}

var _ textv1connect.TextServiceHandler = (*TextHandler)(nil)

func (h *TextHandler) SubmitURL(ctx context.Context, req *connect.Request[textv1.SubmitURLRequest]) (*connect.Response[textv1.SubmitURLResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.Url == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("url is required"))
	}

	if _, err := youtube.ExtractVideoID(req.Msg.Url); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("not a supported youtube url: %w", err))
	}

	language := req.Msg.Language
	if language == "" {
		language = defaultLanguage
	}

	targetLanguage := req.Msg.TargetLanguage
	if targetLanguage == "" {
		targetLanguage = defaultTargetLanguage
	}

	title := "YouTube lesson"
	if fetchedTitle, err := youtube.FetchTitle(ctx, req.Msg.Url); err == nil {
		title = fetchedTitle
	}

	thread, err := h.db.CreateThread(ctx, db.CreateThreadParams{
		UserID:         userID,
		Kind:           "text",
		Language:       language,
		TargetLanguage: targetLanguage,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := h.db.SetThreadTitle(ctx, db.SetThreadTitleParams{ID: thread.ID, Title: pgtype.Text{String: title, Valid: true}}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Content starts empty -- the fetch-transcript job fills it in before
	// handing off to the same analyze/translate stages used for submitted text.
	// Enqueue failure doesn't fail submission.
	row, err := text.SubmitURLAndEnqueue(ctx, h.db, h.jobsClient, db.CreateTextParams{
		UserID:         userID,
		ThreadID:       thread.ID,
		Content:        "",
		Language:       language,
		TargetLanguage: targetLanguage,
		Source:         "youtube",
		Url:            pgtype.Text{String: req.Msg.Url, Valid: true},
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&textv1.SubmitURLResponse{
		Text: textRowToProto(row, nil), ThreadId: thread.ID.String(),
	}), nil
}

func (h *TextHandler) GetText(ctx context.Context, req *connect.Request[textv1.GetTextRequest]) (*connect.Response[textv1.GetTextResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.TextId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("text_id is required"))
	}

	id, err := apiutil.ParseUUID(req.Msg.TextId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid text_id"))
	}

	row, err := h.db.GetText(ctx, db.GetTextParams{ID: id, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}

	tokens, err := h.db.GetTextTokens(ctx, id)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&textv1.GetTextResponse{
		Text: textRowToProto(row, tokens),
	}), nil
}

// GetAudioPlayback resolves a text-token interval to a private, seekable R2
// object URL. The browser seeks within that single asset; it never receives a
// separately materialized sentence clip.
func (h *TextHandler) GetAudioPlayback(ctx context.Context, req *connect.Request[textv1.GetAudioPlaybackRequest]) (*connect.Response[textv1.GetAudioPlaybackResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if h.media == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("audio playback is not configured"))
	}
	if req.Msg.TextId == "" || req.Msg.TokenStart < 0 || req.Msg.TokenEnd < req.Msg.TokenStart {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("text_id and a valid token range are required"))
	}
	id, err := apiutil.ParseUUID(req.Msg.TextId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid text_id"))
	}
	playback, err := h.db.GetTextAudioPlayback(ctx, db.GetTextAudioPlaybackParams{
		ID: id, UserID: userID, Position: req.Msg.TokenStart, Position_2: req.Msg.TokenEnd,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("audio timing is not available for this passage"))
	}
	expiresAt := time.Now().Add(10 * time.Minute)
	url, err := h.media.PresignGet(ctx, playback.StorageKey, time.Until(expiresAt))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	const leadInMillis int32 = 350
	const leadOutMillis int32 = 500
	start := max(playback.StartMillis-leadInMillis, 0)
	end := playback.EndMillis + leadOutMillis

	// The stored envelope spans the whole track; hand back only the slice that
	// covers this playback window so the response stays small.
	var peaks []byte
	var peakHz int32
	if playback.WaveformPeakHz.Valid && playback.WaveformPeakHz.Int32 > 0 && len(playback.WaveformPeaks) > 0 {
		peakHz = playback.WaveformPeakHz.Int32
		lo := int(start) * int(peakHz) / 1000
		hi := int(end)*int(peakHz)/1000 + 1
		lo = min(max(lo, 0), len(playback.WaveformPeaks))
		hi = min(max(hi, lo), len(playback.WaveformPeaks))
		peaks = playback.WaveformPeaks[lo:hi]
	}

	return connect.NewResponse(&textv1.GetAudioPlaybackResponse{
		Url:            url,
		StartMillis:    start,
		EndMillis:      end,
		ContentType:    playback.ContentType,
		ExpiresAt:      expiresAt.UTC().Format(time.RFC3339),
		WaveformPeaks:  peaks,
		WaveformPeakHz: peakHz,
	}), nil
}

func (h *TextHandler) ListTexts(ctx context.Context, req *connect.Request[textv1.ListTextsRequest]) (*connect.Response[textv1.ListTextsResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	pageSize := req.Msg.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}

	params := db.ListTextsParams{
		UserID:   userID,
		PageSize: pageSize + 1, // fetch one extra to determine has_next_page
	}

	if req.Msg.CursorTime != "" && req.Msg.CursorId != "" {
		t, err := time.Parse(time.RFC3339, req.Msg.CursorTime)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid cursor_time"))
		}
		params.CursorTime = pgtype.Timestamptz{Time: t, Valid: true}

		cursorID, err := apiutil.ParseUUID(req.Msg.CursorId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid cursor_id"))
		}
		params.CursorID = cursorID
	}

	rows, err := h.db.ListTexts(ctx, params)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	hasNextPage := len(rows) > int(pageSize)
	if hasNextPage {
		rows = rows[:pageSize]
	}

	textIDs := make([]pgtype.UUID, len(rows))
	for i, row := range rows {
		textIDs[i] = row.ID
	}

	tokensByTextID := make(map[pgtype.UUID][]*db.TextToken)
	if len(textIDs) > 0 {
		allTokens, err := h.db.GetTextTokensForTexts(ctx, textIDs)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		for _, tok := range allTokens {
			tokensByTextID[tok.TextID] = append(tokensByTextID[tok.TextID], tok)
		}
	}

	texts := make([]*textv1.Text, len(rows))
	for i, row := range rows {
		texts[i] = textRowToProto(row, tokensByTextID[row.ID])
	}

	return connect.NewResponse(&textv1.ListTextsResponse{
		Texts:       texts,
		HasNextPage: hasNextPage,
	}), nil
}

func textRowToProto(row *db.Text, tokens []*db.TextToken) *textv1.Text {
	t := &textv1.Text{
		Id:              row.ID.String(),
		Content:         row.Content,
		Language:        row.Language,
		CreatedAt:       row.CreatedAt.Time.Format(time.RFC3339),
		Source:          row.Source,
		Url:             row.Url.String,
		ProcessingSteps: processingSteps(row),
	}
	if row.AnalyzedAt.Valid {
		t.AnalyzedAt = row.AnalyzedAt.Time.Format(time.RFC3339)
	}
	if row.TranslatedAt.Valid {
		t.TranslatedAt = row.TranslatedAt.Time.Format(time.RFC3339)
	}
	t.Tokens = make([]*textv1.Token, len(tokens))
	for i, tok := range tokens {
		t.Tokens[i] = &textv1.Token{
			Surface:         tok.Surface,
			Lemma:           tok.Lemma,
			Pos:             tok.Pos,
			Tense:           tok.Tense,
			Mood:            tok.Mood,
			Person:          tok.Person,
			Number:          tok.Number,
			Frequency:       tok.Frequency,
			FrequencyRank:   tok.FrequencyRank,
			Translation:     tok.Translation,
			AltTranslations: tok.AltTranslations,
			Start:           tok.StartOffset,
			End:             tok.EndOffset,
			Position:        tok.Position,
			LexemeSenseId:   uuidString(tok.LexemeSenseID),
			LexemeId:        uuidString(tok.LexemeID),
		}
	}
	return t
}

func processingSteps(row *db.Text) []*textv1.ProcessingStep {
	// YouTube normally follows the audio pipeline. Only switch the checklist
	// to the legacy caption flow after a real caption fallback was recorded.
	if row.Source == "youtube" && row.TranscriptSource.String != "youtube_caption" {
		audioDownloadedAt := row.AudioDownloadedAt
		transcribedAt := row.TranscribedAt
		// Audio records created before the separate stage timestamps were added
		// already have the old completion timestamp. Preserve an accurate UI
		// history without rewriting those rows.
		if !audioDownloadedAt.Valid {
			audioDownloadedAt = row.TranscriptDownloadedAt
		}
		if !transcribedAt.Valid {
			transcribedAt = row.TranscriptDownloadedAt
		}
		return buildProcessingSteps(
			[]string{"download_audio", "transcribe", "format", "analyze", "translate"},
			[]pgtype.Timestamptz{audioDownloadedAt, transcribedAt, row.TranscriptFormattedAt, row.AnalyzedAt, row.TranslatedAt},
		)
	}
	keys := []string{"download", "format", "analyze", "translate"}
	completed := []pgtype.Timestamptz{
		row.TranscriptDownloadedAt,
		row.TranscriptFormattedAt,
		row.AnalyzedAt,
		row.TranslatedAt,
	}

	return buildProcessingSteps(keys, completed)
}

func buildProcessingSteps(keys []string, completed []pgtype.Timestamptz) []*textv1.ProcessingStep {
	steps := make([]*textv1.ProcessingStep, len(keys))
	active := false
	for i, key := range keys {
		status := textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_PENDING
		completedAt := ""
		if completed[i].Valid {
			status = textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_COMPLETE
			completedAt = completed[i].Time.Format(time.RFC3339)
		} else if !active {
			status = textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_IN_PROGRESS
			active = true
		}
		steps[i] = &textv1.ProcessingStep{Key: key, Status: status, CompletedAt: completedAt}
	}
	return steps
}

// uuidString renders a nullable UUID for the wire, where absence must be the
// empty string. pgtype.UUID.String() on an invalid value returns the all-zero
// UUID, which every client would read as a real id.
func uuidString(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return id.String()
}
