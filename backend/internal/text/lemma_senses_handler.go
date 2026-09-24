package text

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/jobs"
)

// HandleGenerateLemmaSenses backfills normalized, context-free senses for
// lexemes that have no sense at all -- typically secondary POS readings the
// offline dictionary never covered, seeded as "known" by a vocab probe
// (SeedProvisionalKnownWords) with a blank translation because nothing
// existed to attach. There is no source text/occurrence here, so this calls
// TranslatorClient.GenerateLemmaSenses rather than Translate, and persists
// through the same UpsertProvisionalLexemeSenses idempotency the text
// pipeline uses -- a lexeme generated here that's later also hit by
// HandleTranslate's dictionary-gap path collides on the same sense_key as a
// harmless no-op, not a competing row.
func (h *Handlers) HandleGenerateLemmaSenses(ctx context.Context, t *asynq.Task) error {
	var payload jobs.LemmaSenseGenerationPayload
	if err := json.Unmarshal(t.Payload(), &payload); err != nil {
		return fmt.Errorf("unmarshal lemma sense generation payload: %w", err)
	}
	if len(payload.LexemeIDs) == 0 {
		return nil
	}

	lexemeIDs := make([]pgtype.UUID, len(payload.LexemeIDs))
	for i, raw := range payload.LexemeIDs {
		if err := lexemeIDs[i].Scan(raw); err != nil {
			return fmt.Errorf("parse lexeme id %q: %w", raw, err)
		}
	}

	// Re-check right before spending an LLM call: insurance against two
	// overlapping probes requesting the same lexeme, or a retried task
	// re-generating a sense a previous attempt already wrote.
	targetLanguage := payload.TargetLanguage
	if targetLanguage == "" {
		// Tasks enqueued before target language was added were all Spanish to
		// English; retain their meaning while they drain from Redis.
		targetLanguage = "en"
	}
	missing, err := h.queries.GetLexemesByIDsMissingSenses(ctx, db.GetLexemesByIDsMissingSensesParams{
		LexemeIds: lexemeIDs, TargetLanguage: targetLanguage,
	})
	if err != nil {
		return fmt.Errorf("get lexemes missing senses: %w", err)
	}
	if len(missing) == 0 {
		slog.Info("text worker: lemma sense generation found nothing still missing", "requested", len(lexemeIDs))
		return nil
	}

	lemmas := make([]LemmaPOS, len(missing))
	for i, lx := range missing {
		lemmas[i] = LemmaPOS{Lemma: lx.Lemma, Pos: lx.Pos}
	}

	results, err := h.translator.GenerateLemmaSenses(ctx, lemmas, payload.Language, targetLanguage)
	if err != nil {
		return fmt.Errorf("generate lemma senses: %w", err)
	}

	var lexemeIds []pgtype.UUID
	var senseKeys []string
	var senseRanks []int32
	var translations []string
	for i, lx := range missing {
		result, ok := results[i]
		if !ok {
			continue
		}
		for _, sense := range result.Senses {
			gloss := sense.Translation
			if sense.Rank <= 0 || gloss == "" {
				continue
			}
			lexemeIds = append(lexemeIds, lx.LexemeID)
			senseKeys = append(senseKeys, fmt.Sprintf("llm:%s:%d", lx.LexemeID.String(), sense.Rank))
			senseRanks = append(senseRanks, sense.Rank)
			translations = append(translations, gloss)
		}
	}

	if len(lexemeIds) == 0 {
		slog.Info("text worker: lemma sense generation produced no usable senses",
			"requested", len(lexemeIDs), "missing", len(missing))
		return nil
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	qtx := h.queries.WithTx(tx)
	generated, err := qtx.UpsertProvisionalLexemeSenses(ctx, db.UpsertProvisionalLexemeSensesParams{
		LexemeIds:      lexemeIds,
		TargetLanguage: targetLanguage,
		SenseKeys:      senseKeys,
		SenseRanks:     senseRanks,
		Translations:   translations,
	})
	if err != nil {
		return fmt.Errorf("upsert provisional lemma senses: %w", err)
	}

	generatedLexemeIDs := make(map[pgtype.UUID]struct{}, len(generated))
	for _, sense := range generated {
		generatedLexemeIDs[sense.LexemeID] = struct{}{}
	}
	backfillIDs := make([]pgtype.UUID, 0, len(generatedLexemeIDs))
	for id := range generatedLexemeIDs {
		backfillIDs = append(backfillIDs, id)
	}

	// Deliberately unscoped by user: a lexeme's senses are shared, global
	// state, so every user with a blank-translation user_words row on one of
	// these lexemes gets backfilled here, not just whoever's probe triggered
	// generation.
	backfilled, err := qtx.BackfillUserWordPrimaryTranslationsByLexeme(ctx, backfillIDs)
	if err != nil {
		return fmt.Errorf("backfill user word translations by lexeme: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}

	slog.Info("text worker: lemma sense generation complete",
		"requested", len(lexemeIDs),
		"missing", len(missing),
		"lexemes_generated", len(generatedLexemeIDs),
		"user_words_backfilled", backfilled)

	return nil
}
