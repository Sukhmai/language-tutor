// repair_texts finds text pipelines that stopped before their next durable
// stage and re-enqueues that stage. It never changes text data itself.
// Dry-run is the default; --apply sends tasks to the normal worker.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/postgres"
)

type textState struct {
	id, source, transcriptSource                                        string
	hasContent, hasSentences, hasTimings                                bool
	createdAt                                                           time.Time
	analyzedAt, translatedAt, transcriptDownloadedAt, audioDownloadedAt pgtype.Timestamptz
	transcribedAt, formattedAt, alignedAt, excerptsPlannedAt            pgtype.Timestamptz
}

const candidateQuery = `SELECT t.id::text, t.source, COALESCE(t.transcript_source, ''),
       length(btrim(t.content)) > 0, t.created_at,
       t.analyzed_at, t.translated_at, t.transcript_downloaded_at,
       t.audio_downloaded_at, t.transcribed_at, t.transcript_formatted_at,
       t.audio_aligned_at, t.excerpts_planned_at,
       EXISTS (SELECT 1 FROM text_sentence_translations s WHERE s.text_id = t.id),
       EXISTS (SELECT 1 FROM text_token_audio_timings tm
               JOIN text_audio_tracks tat ON tat.id = tm.track_id
               WHERE tat.text_id = t.id AND tat.kind = 'original')
FROM texts t
WHERE ($1::uuid IS NULL OR t.id = $1)
  AND ($1::uuid IS NOT NULL OR t.analyzed_at IS NULL OR t.translated_at IS NULL OR
       (t.source = 'youtube' AND t.excerpts_planned_at IS NULL))
ORDER BY t.created_at, t.id
LIMIT $2`

func candidates(ctx context.Context, pool *pgxpool.Pool, filter pgtype.UUID, limit int) ([]textState, error) {
	rows, err := pool.Query(ctx, candidateQuery, filter, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var states []textState
	for rows.Next() {
		var s textState
		if err := rows.Scan(&s.id, &s.source, &s.transcriptSource, &s.hasContent,
			&s.createdAt, &s.analyzedAt, &s.translatedAt, &s.transcriptDownloadedAt,
			&s.audioDownloadedAt, &s.transcribedAt, &s.formattedAt, &s.alignedAt,
			&s.excerptsPlannedAt, &s.hasSentences, &s.hasTimings); err != nil {
			return nil, err
		}
		states = append(states, s)
	}
	return states, rows.Err()
}

func stageTime(fallback time.Time, times ...pgtype.Timestamptz) time.Time {
	latest := fallback
	for _, stamp := range times {
		if stamp.Valid && stamp.Time.After(latest) {
			latest = stamp.Time
		}
	}
	return latest
}

// nextStages queues prerequisites before a dependent stage. Translation and
// audio alignment can proceed together; either handler then schedules the
// excerpt planner. An unplanned translated video with no sentence rows is a
// legacy or degraded translation and must be translated again before planning.
func nextStages(s textState, now time.Time, olderThan time.Duration) []string {
	old := func(since time.Time) bool { return !since.Add(olderThan).After(now) }
	if s.source == "youtube" && s.excerptsPlannedAt.Valid {
		return nil
	}
	if s.source == "youtube" && !s.hasContent {
		if old(s.createdAt) {
			return []string{jobs.TypeFetchTranscript}
		}
		return nil
	}
	if !s.hasContent {
		return nil
	}
	if !s.analyzedAt.Valid {
		if s.source == "youtube" && !s.formattedAt.Valid {
			if old(stageTime(s.createdAt, s.transcriptDownloadedAt, s.audioDownloadedAt, s.transcribedAt)) {
				return []string{jobs.TypeFormatTranscript}
			}
			return nil
		}
		if old(stageTime(s.createdAt, s.formattedAt)) {
			return []string{jobs.TypeAnalyzeText}
		}
		return nil
	}

	needsTranslation := !s.translatedAt.Valid ||
		(s.source == "youtube" && !s.excerptsPlannedAt.Valid && !s.hasSentences)
	var stages []string
	if needsTranslation && old(stageTime(s.analyzedAt.Time, s.translatedAt)) {
		stages = append(stages, jobs.TypeTranslateText)
	}
	needsAlignment := s.source == "youtube" && s.transcriptSource != "youtube_caption" &&
		!s.alignedAt.Valid && !s.hasTimings
	if needsAlignment && old(s.analyzedAt.Time) {
		stages = append(stages, jobs.TypeAlignTextAudio)
	}
	if needsTranslation || needsAlignment || s.source != "youtube" || s.excerptsPlannedAt.Valid {
		return stages
	}
	if old(stageTime(s.analyzedAt.Time, s.translatedAt, s.alignedAt)) {
		return []string{jobs.TypePlanExcerpts}
	}
	return nil
}

func run(ctx context.Context, apply bool, textID string, olderThan time.Duration, limit int) error {
	if olderThan < 0 || limit < 1 {
		return errors.New("--older-than must be non-negative and --limit must be positive")
	}
	var filter pgtype.UUID
	if textID != "" {
		if err := filter.Scan(textID); err != nil {
			return fmt.Errorf("invalid --text-id: %w", err)
		}
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	defer pool.Close()
	states, err := candidates(ctx, pool, filter, limit)
	if err != nil {
		return fmt.Errorf("list candidate texts: %w", err)
	}
	if textID != "" && len(states) == 0 {
		return fmt.Errorf("text %s not found", textID)
	}

	var client *asynq.Client
	if apply {
		redisURL := os.Getenv("REDIS_URL")
		if redisURL == "" {
			return errors.New("REDIS_URL is required with --apply")
		}
		opt, err := asynq.ParseRedisURI(redisURL)
		if err != nil {
			return fmt.Errorf("redis: %w", err)
		}
		client = jobs.NewClient(opt)
		defer client.Close()
	}

	mode := "dry-run"
	if apply {
		mode = "apply"
	}
	now := time.Now()
	var planned, enqueued, duplicate, failed int
	for _, state := range states {
		stages := nextStages(state, now, olderThan)
		if len(stages) == 0 {
			continue
		}
		planned += len(stages)
		log.Printf("%s text=%s source=%s stages=%s", mode, state.id, state.source, strings.Join(stages, ","))
		for _, stage := range stages {
			if !apply {
				continue
			}
			// A second operator run while this task is pending should not add
			// another copy. The lock expires so a later repair can retry it.
			err := jobs.Enqueue(ctx, client, stage, state.id, asynq.MaxRetry(6), asynq.Unique(24*time.Hour))
			switch {
			case err == nil:
				enqueued++
			case errors.Is(err, asynq.ErrDuplicateTask):
				duplicate++
				log.Printf("already queued text=%s stage=%s", state.id, stage)
			default:
				failed++
				log.Printf("enqueue failed text=%s stage=%s: %v", state.id, stage, err)
			}
		}
	}
	log.Printf("%s: %d candidates, %d stages selected, %d enqueued, %d already queued, %d failed (limit %d)", mode, len(states), planned, enqueued, duplicate, failed, limit)
	if failed > 0 {
		return fmt.Errorf("%d enqueue(s) failed", failed)
	}
	return nil
}

func main() {
	_ = godotenv.Load()
	apply := flag.Bool("apply", false, "enqueue repair tasks (default: dry-run)")
	textID := flag.String("text-id", "", "repair one text UUID")
	olderThan := flag.Duration("older-than", 30*time.Minute, "minimum age of the previous completed stage")
	limit := flag.Int("limit", 500, "maximum candidate texts to inspect in this run")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *apply, *textID, *olderThan, *limit); err != nil {
		log.Fatal(err)
	}
}
