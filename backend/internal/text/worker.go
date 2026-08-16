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
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
)

// Worker pops analyze and translate jobs from Redis. Analyze jobs call the
// analyzer service, resolve lemma frequencies, and write tokens (with empty
// translations) back to Postgres, then enqueue a translate job so tokens
// render immediately without waiting on the network LLM call. Translate
// jobs backfill contextual translations onto the already-written tokens.
type Worker struct {
	rdb        *redis.Client
	pool       *pgxpool.Pool
	queries    *db.Queries
	analyzer   AnalyzerClient
	translator TranslatorClient
}

func NewWorker(rdb *redis.Client, pool *pgxpool.Pool, analyzer AnalyzerClient, translator TranslatorClient) *Worker {
	return &Worker{
		rdb:        rdb,
		pool:       pool,
		queries:    db.New(pool),
		analyzer:   analyzer,
		translator: translator,
	}
}

// Run blocks, processing analyze and translate jobs until ctx is cancelled.
// BRPop watches both queue keys and returns whichever has data first, so a
// single loop (no extra goroutine or worker binary) services both.
func (w *Worker) Run(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}

		results, err := w.rdb.BRPop(ctx, 5*time.Second, analyzeQueueKey, translateQueueKey).Result()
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
		queue, payload := results[0], results[1]
		var procErr error
		switch queue {
		case translateQueueKey:
			procErr = w.processTranslate(ctx, payload)
		default:
			procErr = w.processAnalyze(ctx, payload)
		}
		if procErr != nil {
			slog.Error("text worker: failed to process job", "queue", queue, "err", procErr)
		}
	}
}

// processAnalyze runs local spaCy analysis and lemma-frequency lookup --
// both fast, no network -- and writes tokens with empty translations so
// they render immediately. Translation is enqueued as a separate job rather
// than done inline, since it's the slow network-bound step.
func (w *Worker) processAnalyze(ctx context.Context, payload string) error {
	var job AnalyzeJob
	if err := json.Unmarshal([]byte(payload), &job); err != nil {
		return fmt.Errorf("unmarshal job: %w", err)
	}

	var id pgtype.UUID
	if err := id.Scan(job.TextID); err != nil {
		return fmt.Errorf("parse text id %q: %w", job.TextID, err)
	}

	row, err := w.queries.GetTextByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get text %q: %w", job.TextID, err)
	}

	resp, err := w.analyzer.Analyze(ctx, row.Content, row.Language)
	if err != nil {
		return fmt.Errorf("analyze %q: %w", job.TextID, err)
	}

	frequencies, ranks, err := w.lookupFrequencies(ctx, row.Language, resp.Tokens)
	if err != nil {
		return fmt.Errorf("get lemma frequencies for %q: %w", job.TextID, err)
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
			TextID:          id,
			Position:        int32(i),
			Surface:         tok.Surface,
			Lemma:           tok.Lemma,
			Pos:             tok.Pos,
			Tense:           tok.Tense,
			Mood:            tok.Mood,
			Person:          tok.Person,
			Number:          tok.Number,
			Frequency:       frequencies[strings.ToLower(tok.Lemma)],
			FrequencyRank:   ranks[strings.ToLower(tok.Lemma)],
			Translation:     "",
			AltTranslations: []string{}, // pgx encodes a nil slice as SQL NULL; the column is NOT NULL
			StartOffset:     tok.Start,
			EndOffset:       tok.End,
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

	// Non-fatal: enqueue failure never fails the request/job, matching the
	// convention already used for the initial SubmitText enqueue. A text
	// stuck at analyzed_at set / translated_at never set is an acceptable,
	// visible-in-the-UI degradation (tokens show, lemma fallback covers it).
	if err := EnqueueTranslate(ctx, w.rdb, job.TextID); err != nil {
		slog.Error("text worker: failed to enqueue translate job", "text_id", job.TextID, "err", err)
	}

	return nil
}

// processTranslate backfills contextual translations onto tokens already
// written by processAnalyze. translated_at is set whether or not the
// translation call itself succeeds, so "timestamp presence is the only
// status signal" holds and frontend polling has a real stopping condition.
func (w *Worker) processTranslate(ctx context.Context, payload string) error {
	var job AnalyzeJob
	if err := json.Unmarshal([]byte(payload), &job); err != nil {
		return fmt.Errorf("unmarshal job: %w", err)
	}

	var id pgtype.UUID
	if err := id.Scan(job.TextID); err != nil {
		return fmt.Errorf("parse text id %q: %w", job.TextID, err)
	}

	row, err := w.queries.GetTextByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get text %q: %w", job.TextID, err)
	}

	tokens, err := w.queries.GetTextTokens(ctx, id)
	if err != nil {
		return fmt.Errorf("get text tokens %q: %w", job.TextID, err)
	}

	targetLang := row.TargetLanguage
	if targetLang == "" {
		targetLang = "en"
	}

	analyzerTokens := make([]*analyzerv1.AnalyzerToken, len(tokens))
	for i, tok := range tokens {
		analyzerTokens[i] = &analyzerv1.AnalyzerToken{
			Surface: tok.Surface,
			Lemma:   tok.Lemma,
			Pos:     tok.Pos,
			Tense:   tok.Tense,
			Mood:    tok.Mood,
			Person:  tok.Person,
			Number:  tok.Number,
			Start:   tok.StartOffset,
			End:     tok.EndOffset,
		}
	}

	translations, err := w.translator.Translate(ctx, row.Content, analyzerTokens, row.Language, targetLang)
	if err != nil {
		// Non-fatal: translation is a nice-to-have enrichment. Log and
		// proceed with translated_at set and tokens left untranslated;
		// the hover UI falls back to showing the lemma.
		slog.Error("text worker: translation failed, continuing without translations", "text_id", job.TextID, "err", err)
		translations = map[int32]TokenTranslation{}
	}

	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := w.queries.WithTx(tx)

	for _, tok := range tokens {
		tr, ok := translations[tok.Position]
		if !ok {
			continue
		}
		alts := tr.Alts
		if alts == nil {
			alts = []string{}
		}
		if err := qtx.UpdateTokenTranslation(ctx, db.UpdateTokenTranslationParams{
			Translation:     tr.Primary,
			AltTranslations: alts,
			TextID:          id,
			Position:        tok.Position,
		}); err != nil {
			return fmt.Errorf("update translation for token %d of %q: %w", tok.Position, job.TextID, err)
		}
	}

	if err := qtx.MarkTextTranslated(ctx, id); err != nil {
		return fmt.Errorf("mark text translated %q: %w", job.TextID, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}

	slog.Info("text worker: translation complete", "text_id", job.TextID, "translated_count", len(translations))
	return nil
}

// lookupFrequencies batches a lemma-level frequency lookup for every
// distinct lemma across tokens, keyed by lowercased lemma.
func (w *Worker) lookupFrequencies(ctx context.Context, language string, tokens []*analyzerv1.AnalyzerToken) (map[string]float64, map[string]int32, error) {
	lemmaSet := make(map[string]struct{}, len(tokens))
	for _, tok := range tokens {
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
	if len(lemmas) == 0 {
		return frequencies, ranks, nil
	}

	rows, err := w.queries.GetLemmaFrequencies(ctx, db.GetLemmaFrequenciesParams{
		Language: language,
		Lemmas:   lemmas,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("get lemma frequencies: %w", err)
	}
	for _, r := range rows {
		frequencies[r.Lemma] = r.Frequency
		ranks[r.Lemma] = r.Rank
	}
	return frequencies, ranks, nil
}
