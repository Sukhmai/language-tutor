package text

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/sukhmai/language-tutor/internal/db"
)

// Worker pops analyze jobs from Redis, calls the analyzer service, resolves
// lemma frequencies, and writes annotated tokens back to Postgres.
type Worker struct {
	rdb      *redis.Client
	pool     *pgxpool.Pool
	queries  *db.Queries
	analyzer AnalyzerClient
}

func NewWorker(rdb *redis.Client, pool *pgxpool.Pool, analyzer AnalyzerClient) *Worker {
	return &Worker{
		rdb:      rdb,
		pool:     pool,
		queries:  db.New(pool),
		analyzer: analyzer,
	}
}

// Run blocks, processing analyze jobs until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}

		results, err := w.rdb.BRPop(ctx, 5*time.Second, analyzeQueueKey).Result()
		if err == redis.Nil {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("text worker: brpop: %w", err)
		}

		// BRPop returns [key, value]
		if err := w.process(ctx, results[1]); err != nil {
			slog.Error("text worker: failed to process job", "err", err)
		}
	}
}

func (w *Worker) process(ctx context.Context, payload string) error {
	var job AnalyzeJob
	if err := json.Unmarshal([]byte(payload), &job); err != nil {
		return fmt.Errorf("unmarshal job: %w", err)
	}

	var id pgtype.UUID
	if err := id.Scan(job.TextID); err != nil {
		return fmt.Errorf("parse text id %q: %w", job.TextID, err)
	}

	row, err := w.queries.GetText(ctx, id)
	if err != nil {
		return fmt.Errorf("get text %q: %w", job.TextID, err)
	}

	resp, err := w.analyzer.Analyze(ctx, row.Content, row.Language)
	if err != nil {
		return fmt.Errorf("analyze %q: %w", job.TextID, err)
	}

	lemmaSet := make(map[string]struct{}, len(resp.Tokens))
	for _, tok := range resp.Tokens {
		if tok.Lemma != "" {
			lemmaSet[strings.ToLower(tok.Lemma)] = struct{}{}
		}
	}
	lemmas := make([]string, 0, len(lemmaSet))
	for lemma := range lemmaSet {
		lemmas = append(lemmas, lemma)
	}

	frequencies := make(map[string]float64, len(lemmas))
	ranks := make(map[string]int32, len(lemmas))
	if len(lemmas) > 0 {
		rows, err := w.queries.GetLemmaFrequencies(ctx, db.GetLemmaFrequenciesParams{
			Language: row.Language,
			Lemmas:   lemmas,
		})
		if err != nil {
			return fmt.Errorf("get lemma frequencies for %q: %w", job.TextID, err)
		}
		for _, r := range rows {
			frequencies[r.Lemma] = r.Frequency
			ranks[r.Lemma] = r.Rank
		}
	}

	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := w.queries.WithTx(tx)

	// Idempotent re-processing safety: clears out any tokens from a prior
	// (e.g. manually re-enqueued) analysis of this text before inserting.
	if err := qtx.DeleteTextTokens(ctx, id); err != nil {
		return fmt.Errorf("delete existing tokens for %q: %w", job.TextID, err)
	}

	for i, tok := range resp.Tokens {
		if err := qtx.InsertTextToken(ctx, db.InsertTextTokenParams{
			TextID:        id,
			Position:      int32(i),
			Surface:       tok.Surface,
			Lemma:         tok.Lemma,
			Pos:           tok.Pos,
			Tense:         tok.Tense,
			Mood:          tok.Mood,
			Person:        tok.Person,
			Number:        tok.Number,
			Frequency:     frequencies[strings.ToLower(tok.Lemma)],
			FrequencyRank: ranks[strings.ToLower(tok.Lemma)],
			StartOffset:   tok.Start,
			EndOffset:     tok.End,
		}); err != nil {
			return fmt.Errorf("insert token %q for %q: %w", tok.Surface, job.TextID, err)
		}
	}

	if err := qtx.MarkTextAnalyzed(ctx, id); err != nil {
		return fmt.Errorf("mark text analyzed %q: %w", job.TextID, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}

	slog.Info("text worker: analysis complete", "text_id", job.TextID, "token_count", len(resp.Tokens))
	return nil
}
