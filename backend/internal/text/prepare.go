package text

import (
	"context"
	"encoding/json"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

// PrepareVideo retains the reviewed transcript while obtaining real audio word
// timings. Unlike ordinary submissions it must not silently fall back to captions.
func (h *Handlers) PrepareVideo(ctx context.Context, id pgtype.UUID, reviewed string) error {
	offline := *h
	offline.preparing = true
	offline.analytics = nil
	row, err := offline.queries.GetTextByID(ctx, id)
	if err != nil {
		return err
	}
	videoID, err := youtube.ExtractVideoID(row.Url.String)
	if err != nil {
		return err
	}
	if err := offline.fetchDiarizedTranscript(ctx, id, row, videoID); err != nil {
		return err
	}
	if err := offline.queries.UpdateTextContent(ctx, db.UpdateTextContentParams{ID: id, Content: reviewed}); err != nil {
		return err
	}
	if err := offline.queries.MarkTextTranscriptFormatted(ctx, id); err != nil {
		return err
	}
	return offline.Prepare(ctx, id.String())
}

// Prepare runs the existing stages synchronously for an operator-owned draft.
// No queue or product analytics: preparing a template is not learner activity.
func (h *Handlers) Prepare(ctx context.Context, textID string) error {
	offline := *h
	offline.preparing = true
	offline.analytics = nil
	payload, err := json.Marshal(jobs.TextPayload{TextID: textID})
	if err != nil {
		return err
	}
	task := asynq.NewTask(jobs.TypeAnalyzeText, payload)
	if err := offline.HandleAnalyze(ctx, task); err != nil {
		return err
	}
	if err := offline.HandleTranslate(ctx, task); err != nil {
		return err
	}
	return offline.HandleAlignTextAudio(ctx, task)
}
