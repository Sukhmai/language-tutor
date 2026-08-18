package vocab

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/sukhmai/language-tutor/internal/db"
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
	"github.com/sukhmai/language-tutor/internal/jobs"
)

// Embedder is satisfied by text.AnalyzerClient (structurally, not by
// import -- internal/text already imports internal/vocab for
// MaxContextsPerWord/DistractorCandidate, so importing text.AnalyzerClient
// back here would be a cycle). Any value with a matching Embed method,
// such as the *connectAnalyzerClient built by text.NewAnalyzerClient,
// satisfies this.
type Embedder interface {
	Embed(ctx context.Context, text string, mode analyzerv1.EmbedMode) ([]float32, error)
}

// Handlers holds the Asynq task handler(s) for vocab-related background
// work -- currently just embedding a saved word for later relevance
// retrieval (see db/queries/vocab.sql: GetLearningLemmasByRelevance).
// Mirrors internal/text.Handlers' shape/registration pattern.
type Handlers struct {
	queries  *db.Queries
	embedder Embedder
}

func NewHandlers(pool *pgxpool.Pool, embedder Embedder) *Handlers {
	return &Handlers{
		queries:  db.New(pool),
		embedder: embedder,
	}
}

// HandleEmbedWord embeds a saved word (lemma + one example sentence, when
// one exists yet) so chat can retrieve it by topical relevance instead of
// only recency. Returning an error lets Asynq retry (e.g. the analyzer
// being briefly unavailable) -- embedding is enrichment, not required for
// the word to be usable, but there's no reason not to retry a transient
// failure the way every other job type does.
func (h *Handlers) HandleEmbedWord(ctx context.Context, t *asynq.Task) error {
	var payload jobs.WordPayload
	if err := json.Unmarshal(t.Payload(), &payload); err != nil {
		return fmt.Errorf("vocab: unmarshal payload: %w", err)
	}

	var userWordID pgtype.UUID
	if err := userWordID.Scan(payload.UserWordID); err != nil {
		return fmt.Errorf("vocab: invalid user_word_id %q: %w", payload.UserWordID, err)
	}

	userWord, err := h.queries.GetUserWordByID(ctx, userWordID)
	if err != nil {
		return fmt.Errorf("vocab: load user_word %s: %w", payload.UserWordID, err)
	}

	text := userWord.Lemma
	contexts, err := h.queries.GetRandomWordContexts(ctx, []pgtype.UUID{userWordID})
	if err != nil {
		return fmt.Errorf("vocab: load contexts for %s: %w", payload.UserWordID, err)
	}
	if len(contexts) > 0 && contexts[0].Snippet != "" {
		text = userWord.Lemma + " — " + contexts[0].Snippet
	}

	embedding, err := h.embedder.Embed(ctx, text, analyzerv1.EmbedMode_EMBED_MODE_DOCUMENT)
	if err != nil {
		return fmt.Errorf("vocab: embed %s: %w", payload.UserWordID, err)
	}

	if err := h.queries.UpdateUserWordEmbedding(ctx, db.UpdateUserWordEmbeddingParams{
		ID:        userWordID,
		UserID:    userWord.UserID,
		Embedding: db.NullVector{Vector: pgvector.NewVector(embedding), Valid: true},
	}); err != nil {
		return fmt.Errorf("vocab: save embedding for %s: %w", payload.UserWordID, err)
	}

	return nil
}
