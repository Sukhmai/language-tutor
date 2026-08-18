// embed_frequencies is a one-off backfill that embeds every
// lemma_frequencies row not yet embedded, via the analyzer service's Embed
// RPC (DOCUMENT mode), so GetRelevantUnknownLemmas can rank unknown
// vocabulary suggestions by topical relevance. Run manually after
// load_frequencies.go and whenever the frequency list changes:
//
//	DATABASE_URL=... ANALYZER_URL=... go run ./db/seed/embed_frequencies
package main

import (
	"context"
	"log"
	"os"

	pgvector "github.com/pgvector/pgvector-go"
	"github.com/sukhmai/language-tutor/internal/db"
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/text"
)

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	analyzerURL := os.Getenv("ANALYZER_URL")
	if analyzerURL == "" {
		log.Fatal("ANALYZER_URL is not set")
	}

	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	queries := db.New(pool)
	analyzer := text.NewAnalyzerClient(analyzerURL)

	pending, err := queries.ListLemmaFrequenciesWithoutEmbedding(ctx)
	if err != nil {
		log.Fatalf("list pending lemmas: %v", err)
	}

	total := 0
	for _, row := range pending {
		embedding, err := analyzer.Embed(ctx, row.Lemma, analyzerv1.EmbedMode_EMBED_MODE_DOCUMENT)
		if err != nil {
			log.Printf("embed %s/%s: %v (skipping)", row.Language, row.Lemma, err)
			continue
		}

		if err := queries.UpdateLemmaFrequencyEmbedding(ctx, db.UpdateLemmaFrequencyEmbeddingParams{
			Language:  row.Language,
			Lemma:     row.Lemma,
			Embedding: db.NullVector{Vector: pgvector.NewVector(embedding), Valid: true},
		}); err != nil {
			log.Fatalf("save embedding for %s/%s: %v", row.Language, row.Lemma, err)
		}
		total++
		if total%1000 == 0 {
			log.Printf("embedded %d/%d lemmas", total, len(pending))
		}
	}

	log.Printf("embedded %d/%d lemma frequencies", total, len(pending))
}
