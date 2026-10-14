package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	textv1 "github.com/sukhmai/language-tutor/internal/gen/text/v1"
	"github.com/sukhmai/language-tutor/internal/gen/text/v1/textv1connect"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/languages"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/text"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

const defaultPageSize = 20

const defaultLanguage = "es"

const defaultTargetLanguage = "en"

type TextHandler struct {
	db            *db.Queries
	jobsClient    *asynq.Client
	media         media.Store
	pronunciation text.PronunciationScorer
	analytics     *analytics.Client
}

// maxShadowAudioBytes caps the recording AssessShadowing will forward to the
// scorer. A shadowed line is a few seconds of 16 kHz mono 16-bit PCM (~32 KB/s),
// so 2 MB is generous headroom over Azure's 30-second ceiling while still
// rejecting a runaway upload before it reaches the vendor.
const maxShadowAudioBytes = 2 << 20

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

	// The gloss language is the learner's native language; the video's own
	// language is a guess until the worker detects it and re-homes the text.
	targetLanguage := req.Msg.TargetLanguage
	if targetLanguage == "" {
		targetLanguage = defaultTargetLanguage
		if native, err := h.db.GetNativeLanguage(ctx, userID); err == nil && native != "" {
			targetLanguage = native
		}
	}
	language := req.Msg.Language
	if language == "" {
		language = defaultLanguage
	}
	// A guess that is the learner's own language can't be the language they
	// are studying; fall back until detection re-homes the text.
	if language == targetLanguage {
		language = defaultLanguage
		if language == targetLanguage {
			language = defaultTargetLanguage
		}
	}
	if !languages.IsSupported(language, targetLanguage) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported language pair"))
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
	h.analytics.Capture(userID.String(), "video submitted", map[string]any{
		"text_id": row.ID.String(), "thread_id": thread.ID.String(),
		"language": language, "target_language": targetLanguage, "source": "youtube",
	})

	return connect.NewResponse(&textv1.SubmitURLResponse{
		Text: textRowToProto(row, nil, nil, false), ThreadId: thread.ID.String(),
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
	sentenceTranslations, err := h.db.GetTextSentenceTranslations(ctx, id)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if lesson, err := h.db.GetWelcomeForText(ctx, db.GetWelcomeForTextParams{TextID: id, UserID: userID}); err == nil {
		h.analytics.CaptureOnce(userID.String(), "welcome lesson opened", id.String(), map[string]any{
			"text_id": id.String(), "thread_id": row.ThreadID.String(), "lesson_version": lesson.Version,
			"language": lesson.Language, "target_language": lesson.TargetLanguage,
		})
	}

	legacyAligned, err := h.legacyAlignedTextIDs(ctx, []*db.Text{row})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&textv1.GetTextResponse{
		Text: textRowToProto(row, tokens, sentenceTranslations, legacyAligned[row.ID]),
	}), nil
}

// ConfirmTextLanguage answers the "what language is spoken?" prompt raised
// when audio detection was below the confidence cutoff: it re-homes the video
// to the chosen language's course and resumes the pipeline at formatting.
// Re-homing is idempotent and the pending flag clears last, so a failed call
// can simply be retried.
func (h *TextHandler) ConfirmTextLanguage(ctx context.Context, req *connect.Request[textv1.ConfirmTextLanguageRequest]) (*connect.Response[textv1.ConfirmTextLanguageResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := apiutil.ParseUUID(req.Msg.TextId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid text_id"))
	}
	if !slices.Contains(languages.Codes(), req.Msg.Language) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported language"))
	}
	row, err := h.db.GetText(ctx, db.GetTextParams{ID: id, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if !row.LanguageConfirmationPending {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("text is not waiting on a language"))
	}

	var trackID *pgtype.UUID
	if track, err := h.db.GetTextAudioTrack(ctx, id); err == nil {
		trackID = &track.ID
	}
	from, err := text.RehomeText(ctx, h.db, row, trackID, req.Msg.Language)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := h.db.ClearTextLanguageConfirmation(ctx, id); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	row.LanguageConfirmationPending = false
	// Like submission, resuming is fire-and-forget at the request level: the
	// answer is saved, and a missed enqueue is logged rather than surfaced.
	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeFormatTranscript, id.String(), asynq.MaxRetry(6)); err != nil {
		slog.Error("confirm text language: enqueue format failed", "text_id", id.String(), "err", err)
	}
	h.analytics.Capture(userID.String(), "video language confirmed", map[string]any{
		"text_id": id.String(), "detected_language": row.DetectedLanguage.String,
		"language": row.Language, "target_language": row.TargetLanguage, "changed_guess": req.Msg.Language != row.DetectedLanguage.String,
		"rehomed_from": from,
	})
	return connect.NewResponse(&textv1.ConfirmTextLanguageResponse{
		Text: textRowToProto(row, nil, nil, false),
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
	return audioPlayback(ctx, h.db, h.media, id, userID, req.Msg.TokenStart, req.Msg.TokenEnd)
}

// audioPlayback resolves [tokenStart, tokenEnd] of a text owned by ownerID.
// Shared with the public share preview, which passes the lesson owner's id
// after resolving an active share link.
func audioPlayback(ctx context.Context, q *db.Queries, store media.Store, id, ownerID pgtype.UUID, tokenStart, tokenEnd int32) (*connect.Response[textv1.GetAudioPlaybackResponse], error) {
	playback, err := q.GetTextAudioPlayback(ctx, db.GetTextAudioPlaybackParams{
		ID: id, UserID: ownerID, Position: tokenStart, Position_2: tokenEnd,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("audio timing is not available for this passage"))
	}
	expiresAt := time.Now().Add(10 * time.Minute)
	url, err := store.PresignGet(ctx, playback.StorageKey, time.Until(expiresAt))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	// Cut inside the silence around the passage, not a fixed pad that pulls
	// neighbouring words in. Without neighbour timings the caps alone apply.
	prevEnd, nextStart := int32(-1), int32(-1)
	if n, err := q.GetTextAudioNeighborTimings(ctx, db.GetTextAudioNeighborTimingsParams{
		TextID: id, Position: tokenStart, Position_2: tokenEnd,
	}); err == nil {
		prevEnd, nextStart = n.PrevEndMillis, n.NextStartMillis
	}
	start, end := playbackWindow(playback.StartMillis, playback.EndMillis, prevEnd, nextStart)

	// The stored envelope spans the whole track; hand back only the slice that
	// covers this playback window so the response stays small.
	peaks, peakHz := waveformWindow(playback.WaveformPeaks, playback.WaveformPeakHz.Int32, start, end)

	// Native per-word boundaries for the same window, rebased to the padded
	// origin (the same shift applied to the peak slice) so the client can draw
	// word ticks on the envelope. Best-effort: a text with no per-token timings
	// simply returns no words.
	var words []*textv1.AudioWord
	if timings, err := q.GetTextTokenAudioTimingsInRange(ctx, db.GetTextTokenAudioTimingsInRangeParams{
		TextID: id, Position: tokenStart, Position_2: tokenEnd,
	}); err == nil {
		words = make([]*textv1.AudioWord, 0, len(timings))
		for _, t := range timings {
			words = append(words, &textv1.AudioWord{
				Surface:     t.Surface,
				StartMillis: max(t.StartMillis-start, 0),
				EndMillis:   max(t.EndMillis-start, 0),
			})
		}
	}

	return connect.NewResponse(&textv1.GetAudioPlaybackResponse{
		Url:            url,
		StartMillis:    start,
		EndMillis:      end,
		ContentType:    playback.ContentType,
		ExpiresAt:      expiresAt.UTC().Format(time.RFC3339),
		WaveformPeaks:  peaks,
		WaveformPeakHz: peakHz,
		Words:          words,
	}), nil
}

// Caps on the audio kept around a passage's first and last aligned word.
const (
	maxLeadInMillis  int32 = 150
	maxLeadOutMillis int32 = 200
)

// playbackWindow returns the clip bounds for a passage spanning [first, last]
// ms. Each side extends into the gap to the neighbouring word by half that
// gap, up to maxLeadInMillis / maxLeadOutMillis, so the cut lands in the
// silence between words and no neighbour leaks in. prevEnd / nextStart are the
// neighbours' edges, or negative when there is no neighbour (track edge),
// where only the cap applies. Overlapping neighbours get no padding.
func playbackWindow(first, last, prevEnd, nextStart int32) (start, end int32) {
	lead, tail := maxLeadInMillis, maxLeadOutMillis
	if prevEnd >= 0 {
		lead = min(lead, max(first-prevEnd, 0)/2)
	}
	if nextStart >= 0 {
		tail = min(tail, max(nextStart-last, 0)/2)
	}
	return max(first-lead, 0), last + tail
}

// waveformWindow slices a whole-track amplitude envelope down to the
// [start, end] millisecond window. It returns the zero value when the track
// has no envelope.
func waveformWindow(all []byte, hz, start, end int32) ([]byte, int32) {
	if hz <= 0 || len(all) == 0 {
		return nil, 0
	}
	lo := int(start) * int(hz) / 1000
	hi := int(end)*int(hz)/1000 + 1
	lo = min(max(lo, 0), len(all))
	hi = min(max(hi, lo), len(all))
	return all[lo:hi], hz
}

// GetTranscriptTiming returns absolute-track-time per-token alignment for an
// entire text, for syncing a transcript against a video the client plays
// through its own surface (e.g. an embedded YouTube iframe). Unlike
// GetAudioPlayback this never resolves a playback URL or waveform and takes
// no token range -- it's a pure timing lookup.
func (h *TextHandler) GetTranscriptTiming(ctx context.Context, req *connect.Request[textv1.GetTranscriptTimingRequest]) (*connect.Response[textv1.GetTranscriptTimingResponse], error) {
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

	rows, err := h.db.GetTextTranscriptTiming(ctx, db.GetTextTranscriptTimingParams{ID: id, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	timings := make([]*textv1.TranscriptTiming, 0, len(rows))
	for _, r := range rows {
		timings = append(timings, &textv1.TranscriptTiming{
			Position:    r.Position,
			StartMillis: r.StartMillis,
			EndMillis:   r.EndMillis,
		})
	}

	return connect.NewResponse(&textv1.GetTranscriptTimingResponse{Timings: timings}), nil
}

// AssessShadowing scores one recording of a selected phrase. The segmental
// scores (accuracy / fluency / completeness / per-word / per-phoneme) come from
// the configured PronunciationScorer inline and are returned right away; the
// rhythm-and-intonation comparison against this text's own native audio is left
// to a background job the client polls for with GetShadowingAttempt.
func (h *TextHandler) AssessShadowing(ctx context.Context, req *connect.Request[textv1.AssessShadowingRequest]) (*connect.Response[textv1.AssessShadowingResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if h.pronunciation == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("pronunciation scoring is not configured"))
	}
	if req.Msg.TextId == "" || req.Msg.TokenStart < 0 || req.Msg.TokenEnd < req.Msg.TokenStart {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("text_id and a valid token range are required"))
	}
	switch {
	case len(req.Msg.Audio) == 0:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("audio is required"))
	case len(req.Msg.Audio) > maxShadowAudioBytes:
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("audio exceeds %d bytes", maxShadowAudioBytes))
	case req.Msg.AudioContentType != "audio/wav":
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("audio_content_type must be audio/wav"))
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
	reference := referencePhrase(row.Content, tokens, req.Msg.TokenStart, req.Msg.TokenEnd)
	if reference == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("the token range selects no words"))
	}

	score, err := h.pronunciation.Score(ctx, text.ScoreRequest{
		Language:      row.Language,
		ReferenceText: reference,
		WAV:           req.Msg.Audio,
	})
	if err != nil {
		if errors.Is(err, text.ErrNoSpeechRecognized) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("no speech was detected in the recording"))
		}
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("pronunciation scoring failed: %w", err))
	}

	// The learner clip is persisted only so the prosody job can read it back;
	// the job deletes it when done. Without media configured there is no clip to
	// compare, so prosody is reported unavailable rather than pending.
	var audioKey pgtype.Text
	if h.media != nil {
		key := "shadow/" + uuid.NewString() + ".wav"
		if _, err := h.media.PutBytes(ctx, key, req.Msg.Audio, "audio/wav"); err != nil {
			slog.Warn("shadow: could not store recording for prosody scoring", "err", err)
		} else {
			audioKey = pgtype.Text{String: key, Valid: true}
		}
	}

	prosodyStatus := "unavailable"
	if audioKey.Valid {
		prosodyStatus = "pending"
	}

	attempt, err := h.db.CreatePronunciationAttempt(ctx, db.CreatePronunciationAttemptParams{
		UserID:            userID,
		TextID:            id,
		TokenStart:        req.Msg.TokenStart,
		TokenEnd:          req.Msg.TokenEnd,
		ReferenceText:     reference,
		Language:          row.Language,
		Provider:          "azure",
		PronScore:         pgFloat(score.PronScore),
		AccuracyScore:     pgFloat(score.Accuracy),
		FluencyScore:      pgFloat(score.Fluency),
		CompletenessScore: pgFloat(score.Completeness),
		ProviderRaw:       providerRaw(score.Raw),
		ProsodyStatus:     prosodyStatus,
		AudioStorageKey:   audioKey,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("record pronunciation attempt: %w", err))
	}

	if audioKey.Valid {
		if err := jobs.EnqueueShadowProsody(ctx, h.jobsClient, uuidString(attempt.ID), asynq.MaxRetry(3)); err != nil {
			slog.Warn("shadow: could not enqueue prosody job", "attempt_id", uuidString(attempt.ID), "err", err)
			prosodyStatus = "unavailable"
			_ = h.db.SetPronunciationAttemptProsody(ctx, db.SetPronunciationAttemptProsodyParams{
				ID:            attempt.ID,
				ProsodyStatus: prosodyStatus,
			})
		}
	}
	h.analytics.Capture(userID.String(), "pronunciation attempt completed", map[string]any{
		"text_id": id.String(), "attempt_id": attempt.ID.String(),
		"language": row.Language, "target_language": row.TargetLanguage,
		"token_count":         req.Msg.TokenEnd - req.Msg.TokenStart + 1,
		"pronunciation_score": score.PronScore, "accuracy_score": score.Accuracy,
		"fluency_score": score.Fluency, "completeness_score": score.Completeness,
		"prosody_status": prosodyStatus,
	})

	return connect.NewResponse(&textv1.AssessShadowingResponse{
		AttemptId:         uuidString(attempt.ID),
		PronScore:         score.PronScore,
		AccuracyScore:     score.Accuracy,
		FluencyScore:      score.Fluency,
		CompletenessScore: score.Completeness,
		Words:             shadowWordsToProto(score.Words),
		ProsodyStatus:     prosodyStatus,
		Prosody:           &textv1.ShadowProsody{},
	}), nil
}

// GetShadowingAttempt returns the current prosody state for one attempt, polled
// by the client until prosody_status leaves "pending".
func (h *TextHandler) GetShadowingAttempt(ctx context.Context, req *connect.Request[textv1.GetShadowingAttemptRequest]) (*connect.Response[textv1.GetShadowingAttemptResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.AttemptId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("attempt_id is required"))
	}
	attemptID, err := apiutil.ParseUUID(req.Msg.AttemptId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid attempt_id"))
	}
	attempt, err := h.db.GetPronunciationAttempt(ctx, db.GetPronunciationAttemptParams{ID: attemptID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such attempt"))
	}
	prosody := &textv1.ShadowProsody{
		PaceRatio:       floatOrZero(attempt.PaceRatio),
		RhythmScore:     floatOrZero(attempt.RhythmScore),
		IntonationScore: floatOrZero(attempt.IntonationScore),
	}
	if len(attempt.ProsodyDetail) > 0 {
		var detail text.ProsodyDetail
		if err := json.Unmarshal(attempt.ProsodyDetail, &detail); err == nil {
			prosody.NativePitch = detail.NativePitch
			prosody.LearnerPitch = detail.LearnerPitch
		}
	}
	return connect.NewResponse(&textv1.GetShadowingAttemptResponse{
		ProsodyStatus: attempt.ProsodyStatus,
		Prosody:       prosody,
	}), nil
}

// GetShadowingPlayback issues a short-lived presigned GET for one attempt's
// learner recording, so the feedback panel can play the take back against the
// native clip. Separate from GetShadowingAttempt, which the client polls.
func (h *TextHandler) GetShadowingPlayback(ctx context.Context, req *connect.Request[textv1.GetShadowingPlaybackRequest]) (*connect.Response[textv1.GetShadowingPlaybackResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if h.media == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("audio playback is not configured"))
	}
	if req.Msg.AttemptId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("attempt_id is required"))
	}
	attemptID, err := apiutil.ParseUUID(req.Msg.AttemptId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid attempt_id"))
	}
	attempt, err := h.db.GetPronunciationAttempt(ctx, db.GetPronunciationAttemptParams{ID: attemptID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such attempt"))
	}
	if !attempt.AudioStorageKey.Valid {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("that recording is no longer available"))
	}
	expiresAt := time.Now().Add(10 * time.Minute)
	url, err := h.media.PresignGet(ctx, attempt.AudioStorageKey.String, time.Until(expiresAt))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&textv1.GetShadowingPlaybackResponse{
		Url:         url,
		ContentType: "audio/wav",
		ExpiresAt:   expiresAt.UTC().Format(time.RFC3339),
	}), nil
}

// DeleteShadowingRecording removes one attempt's learner recording, fired by
// the client when it closes the feedback panel. Best-effort and idempotent: a
// missing object or already-cleared key is not an error.
func (h *TextHandler) DeleteShadowingRecording(ctx context.Context, req *connect.Request[textv1.DeleteShadowingRecordingRequest]) (*connect.Response[textv1.DeleteShadowingRecordingResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.AttemptId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("attempt_id is required"))
	}
	attemptID, err := apiutil.ParseUUID(req.Msg.AttemptId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid attempt_id"))
	}
	attempt, err := h.db.GetPronunciationAttempt(ctx, db.GetPronunciationAttemptParams{ID: attemptID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such attempt"))
	}
	if attempt.AudioStorageKey.Valid && h.media != nil {
		if err := h.media.Delete(ctx, attempt.AudioStorageKey.String); err != nil {
			slog.Warn("shadow: could not delete recording on close", "attempt_id", req.Msg.AttemptId, "err", err)
		}
		if err := h.db.ClearPronunciationAttemptAudioKey(ctx, attemptID); err != nil {
			slog.Warn("shadow: could not clear audio key on close", "attempt_id", req.Msg.AttemptId, "err", err)
		}
	}
	return connect.NewResponse(&textv1.DeleteShadowingRecordingResponse{}), nil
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

	legacyAligned, err := h.legacyAlignedTextIDs(ctx, rows)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	texts := make([]*textv1.Text, len(rows))
	for i, row := range rows {
		texts[i] = textRowToProto(row, tokensByTextID[row.ID], nil, legacyAligned[row.ID])
	}

	return connect.NewResponse(&textv1.ListTextsResponse{
		Texts:       texts,
		HasNextPage: hasNextPage,
	}), nil
}

// legacyAlignedTextIDs finds audio-pipeline rows that were aligned before
// texts.audio_aligned_at existed, so their align step doesn't read as pending
// forever. Transitional: remove (and the legacyAligned parameters) once the
// backfill migration has run in production.
func (h *TextHandler) legacyAlignedTextIDs(ctx context.Context, rows []*db.Text) (map[pgtype.UUID]bool, error) {
	var ids []pgtype.UUID
	for _, row := range rows {
		if usesAudioPipeline(row) && row.AnalyzedAt.Valid && !row.AudioAlignedAt.Valid {
			ids = append(ids, row.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	aligned, err := h.db.ListTextIDsWithTokenAudioTimings(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[pgtype.UUID]bool, len(aligned))
	for _, id := range aligned {
		out[id] = true
	}
	return out, nil
}

func textRowToProto(row *db.Text, tokens []*db.TextToken, sentenceTranslations []*db.TextSentenceTranslation, legacyAligned bool) *textv1.Text {
	t := &textv1.Text{
		Id:              row.ID.String(),
		Content:         row.Content,
		Language:        row.Language,
		TargetLanguage:  row.TargetLanguage,
		CreatedAt:       row.CreatedAt.Time.Format(time.RFC3339),
		Source:          row.Source,
		Url:             row.Url.String,
		ProcessingSteps: processingSteps(row, legacyAligned),
		LanguagePending: languagePending(row),
	}
	if row.LanguageConfirmationPending {
		t.LanguageConfirmation = &textv1.LanguageConfirmation{DetectedLanguage: row.DetectedLanguage.String, CandidateLanguages: row.DetectedLanguageCandidates}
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
	t.SentenceTranslations = make([]*textv1.SentenceTranslation, len(sentenceTranslations))
	for i, sentence := range sentenceTranslations {
		t.SentenceTranslations[i] = &textv1.SentenceTranslation{
			Position:    sentence.Position,
			SourceStart: sentence.SourceStartOffset,
			SourceEnd:   sentence.SourceEndOffset,
			TokenStart:  sentence.TokenStart,
			TokenEnd:    sentence.TokenEnd,
			SourceText:  sentence.SourceText,
			Translation: sentence.Translation,
			Chunks:      translationChunksToProto(sentence.Chunks),
		}
	}
	return t
}

// translationChunksToProto decodes the persisted alignment. A malformed or
// empty value yields no chunks, which clients treat as "not aligned".
func translationChunksToProto(raw []byte) []*textv1.TranslationChunk {
	if len(raw) == 0 {
		return nil
	}
	var stored []struct {
		TokenStart  int32 `json:"token_start"`
		TokenEnd    int32 `json:"token_end"`
		TargetStart int32 `json:"target_start"`
		TargetEnd   int32 `json:"target_end"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil
	}
	chunks := make([]*textv1.TranslationChunk, len(stored))
	for i, c := range stored {
		chunks[i] = &textv1.TranslationChunk{
			TokenStart: c.TokenStart, TokenEnd: c.TokenEnd,
			TargetStart: c.TargetStart, TargetEnd: c.TargetEnd,
		}
	}
	return chunks
}

// usesAudioPipeline reports whether a text follows the audio pipeline. YouTube
// normally does; only a recorded caption fallback switches it to the legacy
// caption flow.
func usesAudioPipeline(row *db.Text) bool {
	return row.Source == "youtube" && row.TranscriptSource.String != "youtube_caption"
}

// processingSteps is the checklist the reading view renders and polls until
// every step is complete. Translation and alignment run in parallel after
// analysis; the excerpt plan is written by a queued task once both are done,
// so that step completes on excerpts_planned_at, not on translate/align:
// completing earlier makes the page fetch excerpts before the plan exists.
func processingSteps(row *db.Text, legacyAligned bool) []*textv1.ProcessingStep {
	if usesAudioPipeline(row) {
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
		alignedAt := row.AudioAlignedAt
		if !alignedAt.Valid && legacyAligned {
			alignedAt = row.AnalyzedAt
		}
		steps := buildProcessingSteps(
			[]string{"download_audio", "transcribe", "format", "analyze", "translate", "align", "excerpts"},
			[]pgtype.Timestamptz{audioDownloadedAt, transcribedAt, row.TranscriptFormattedAt, row.AnalyzedAt, row.TranslatedAt, alignedAt, row.ExcerptsPlannedAt},
		)
		// buildProcessingSteps marks only the first pending step as in
		// progress, but alignment runs alongside translation.
		if align := steps[5]; row.AnalyzedAt.Valid && align.Status == textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_PENDING {
			align.Status = textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_IN_PROGRESS
		}
		return steps
	}
	keys := []string{"download", "format", "analyze", "translate"}
	completed := []pgtype.Timestamptz{
		row.TranscriptDownloadedAt,
		row.TranscriptFormattedAt,
		row.AnalyzedAt,
		row.TranslatedAt,
	}
	// Caption-fallback videos have no audio, so their excerpts are text-only,
	// but are still planned by the same queued task after translation.
	if row.Source == "youtube" {
		keys = append(keys, "excerpts")
		completed = append(completed, row.ExcerptsPlannedAt)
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

// referencePhrase rebuilds the selected phrase from the stored tokens, the
// server-side mirror of the frontend's selectedText(): slice the original
// content between the first and last in-range token's codepoint offsets so
// inter-word spacing is preserved. The client's phrase is never trusted as the
// scorer's reference.
func referencePhrase(content string, tokens []*db.TextToken, start, end int32) string {
	var lo, hi int32 = -1, -1
	for _, tok := range tokens {
		if tok.Position < start || tok.Position > end {
			continue
		}
		if lo == -1 || tok.StartOffset < lo {
			lo = tok.StartOffset
		}
		if tok.EndOffset > hi {
			hi = tok.EndOffset
		}
	}
	if lo == -1 || hi <= lo {
		return ""
	}
	runes := []rune(content)
	if int(hi) > len(runes) {
		hi = int32(len(runes))
	}
	return strings.TrimSpace(string(runes[lo:hi]))
}

func pgFloat(v float64) pgtype.Float8 {
	return pgtype.Float8{Float64: v, Valid: true}
}

func floatOrZero(v pgtype.Float8) float64 {
	if !v.Valid {
		return 0
	}
	return v.Float64
}

// providerRaw guards the NOT NULL provider_raw column: an empty scorer payload
// is stored as an empty JSON object rather than a NULL.
func providerRaw(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return []byte("{}")
	}
	return raw
}

func shadowWordsToProto(words []text.ScoredWord) []*textv1.ShadowWordScore {
	out := make([]*textv1.ShadowWordScore, len(words))
	for i, w := range words {
		phonemes := make([]*textv1.ShadowPhonemeScore, len(w.Phonemes))
		for j, p := range w.Phonemes {
			phonemes[j] = &textv1.ShadowPhonemeScore{Phoneme: p.Symbol, AccuracyScore: p.Score}
		}
		out[i] = &textv1.ShadowWordScore{
			Surface:        w.Surface,
			AccuracyScore:  w.Score,
			ErrorType:      w.ErrorType,
			Phonemes:       phonemes,
			StartMillis:    int32(w.StartMillis),
			DurationMillis: int32(w.DurationMillis),
		}
	}
	return out
}
