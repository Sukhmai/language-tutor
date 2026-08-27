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
	"github.com/sukhmai/language-tutor/internal/vocab"
)

// probeContextInsert is one element of InsertWordContexts' JSONB payload.
// LexemeSenseID is the empty string when unresolved -- the query NULLIFs it
// back to SQL NULL, matching tokenTranslationUpdate's convention.
type probeContextInsert struct {
	UserWordID    string   `json:"user_word_id"`
	TextID        string   `json:"text_id"`
	StartOffset   int32    `json:"start_offset"`
	EndOffset     int32    `json:"end_offset"`
	TokenPosition int32    `json:"token_position"`
	Snippet       string   `json:"snippet"`
	Pos           string   `json:"pos"`
	Translation   string   `json:"translation"`
	Alts          []string `json:"alts"`
	LexemeSenseID string   `json:"lexeme_sense_id"`
}

// HandleBackfillProbeWordContexts fills in word_contexts for words a vocab
// probe just bulk-seeded into user_words (SeedProvisionalKnownWords), for
// any that already occur in the user's already-analyzed texts. Mirrors
// backfillContexts (internal/api/vocab.go, the save-time single-word path)
// but scoped by lexeme rather than sense -- a probe-seeded word has no
// occurrence to pin a sense to -- and done as one linear pass over the
// user's tokens rather than one query per seeded word, since a probe can
// seed thousands of words in one submission.
func (h *Handlers) HandleBackfillProbeWordContexts(ctx context.Context, t *asynq.Task) error {
	var payload jobs.ProbeContextBackfillPayload
	if err := json.Unmarshal(t.Payload(), &payload); err != nil {
		return fmt.Errorf("unmarshal probe context backfill payload: %w", err)
	}
	if len(payload.LexemeIDs) == 0 {
		return nil
	}
	if len(payload.LexemeIDs) != len(payload.UserWordIDs) {
		return fmt.Errorf("probe context backfill payload: %d lexeme ids but %d user word ids", len(payload.LexemeIDs), len(payload.UserWordIDs))
	}

	var userID pgtype.UUID
	if err := userID.Scan(payload.UserID); err != nil {
		return fmt.Errorf("parse user id %q: %w", payload.UserID, err)
	}

	lexemeIDs := make([]pgtype.UUID, len(payload.LexemeIDs))
	userWordIDByLexeme := make(map[pgtype.UUID]pgtype.UUID, len(payload.LexemeIDs))
	for i, raw := range payload.LexemeIDs {
		if err := lexemeIDs[i].Scan(raw); err != nil {
			return fmt.Errorf("parse lexeme id %q: %w", raw, err)
		}
		var userWordID pgtype.UUID
		if err := userWordID.Scan(payload.UserWordIDs[i]); err != nil {
			return fmt.Errorf("parse user word id %q: %w", payload.UserWordIDs[i], err)
		}
		userWordIDByLexeme[lexemeIDs[i]] = userWordID
	}

	matches, err := h.queries.FindOtherLexemeOccurrencesBulk(ctx, db.FindOtherLexemeOccurrencesBulkParams{
		UserID:         userID,
		Language:       payload.Language,
		LexemeIds:      lexemeIDs,
		PerLexemeLimit: vocab.BackfillContextLimit,
	})
	if err != nil {
		return fmt.Errorf("find other lexeme occurrences: %w", err)
	}
	if len(matches) == 0 {
		slog.Info("text worker: probe context backfill found no matching occurrences", "lexemes", len(lexemeIDs))
		return nil
	}

	textIDSet := make(map[pgtype.UUID]struct{}, len(matches))
	for _, m := range matches {
		textIDSet[m.TextID] = struct{}{}
	}
	textIDs := make([]pgtype.UUID, 0, len(textIDSet))
	for id := range textIDSet {
		textIDs = append(textIDs, id)
	}
	texts, err := h.queries.GetTextsByIDs(ctx, textIDs)
	if err != nil {
		return fmt.Errorf("get texts for backfill: %w", err)
	}
	contentByText := make(map[pgtype.UUID]string, len(texts))
	for _, text := range texts {
		contentByText[text.ID] = text.Content
	}

	inserts := make([]probeContextInsert, 0, len(matches))
	for _, m := range matches {
		content, ok := contentByText[m.TextID]
		if !ok {
			slog.Warn("text worker: probe context backfill missing text content", "text_id", m.TextID.String())
			continue
		}
		userWordID, ok := userWordIDByLexeme[m.LexemeID]
		if !ok {
			slog.Warn("text worker: probe context backfill missing user_word for lexeme", "lexeme_id", m.LexemeID.String())
			continue
		}
		snippet, start, end := vocab.ExtractSnippetWithOffsets(content, m.StartOffset, m.EndOffset)
		lexemeSenseID := ""
		if m.LexemeSenseID.Valid {
			lexemeSenseID = m.LexemeSenseID.String()
		}
		alts := m.AltTranslations
		if alts == nil {
			alts = []string{}
		}
		inserts = append(inserts, probeContextInsert{
			UserWordID:    userWordID.String(),
			TextID:        m.TextID.String(),
			StartOffset:   start,
			EndOffset:     end,
			TokenPosition: m.Position,
			Snippet:       snippet,
			Pos:           m.Pos,
			Translation:   m.Translation,
			Alts:          alts,
			LexemeSenseID: lexemeSenseID,
		})
	}
	if len(inserts) == 0 {
		return nil
	}

	payloadJSON, err := json.Marshal(inserts)
	if err != nil {
		return fmt.Errorf("marshal probe context inserts: %w", err)
	}
	inserted, err := h.queries.InsertWordContexts(ctx, payloadJSON)
	if err != nil {
		return fmt.Errorf("insert word contexts: %w", err)
	}

	slog.Info("text worker: probe context backfill complete",
		"lexemes_requested", len(lexemeIDs),
		"tokens_matched", len(matches),
		"contexts_inserted", inserted)

	return nil
}
