package text

import (
	"context"

	"github.com/hibiken/asynq"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/jobs"
)

// SubmitURLAndEnqueue inserts a new texts row (empty content, awaiting a
// transcript fetch) and fires a non-blocking fetch-transcript job for it.
// Used by TextHandler.SubmitURL (source "youtube").
func SubmitURLAndEnqueue(ctx context.Context, queries *db.Queries, jobsClient *asynq.Client, params db.CreateTextParams) (*db.Text, error) {
	row, err := queries.CreateText(ctx, params)
	if err != nil {
		return nil, err
	}
	_ = jobs.Enqueue(ctx, jobsClient, jobs.TypeFetchTranscript, row.ID.String(), asynq.MaxRetry(6))
	return row, nil
}
