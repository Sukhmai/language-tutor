// backfill_token_frequencies refreshes saved token frequency and rank after
// offline reference data is loaded. It leaves linguistic analysis and
// translations untouched. Run after load_frequencies and
// load_lexeme_frequencies, from backend/:
//
//  DATABASE_URL=... go run ./db/seed/backfill_token_frequencies -language en
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"regexp"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/postgres"
)

const batchSize = 2000

var languageCode = regexp.MustCompile(`^[a-z]{2,3}$`)

func main() {
	language := flag.String("language", "", "source language to backfill")
	flag.Parse()
	if !languageCode.MatchString(*language) {
		log.Fatal("-language is required and must be a lowercase language code")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	var cursor pgtype.UUID
	total := int64(0)
	for {
		var last pgtype.UUID
		var updated int64
		err := pool.QueryRow(ctx, `
			WITH batch AS (
				SELECT tt.id, t.language, lower(tt.lemma) AS lemma,
				       CASE WHEN tt.pos = 'AUX' THEN 'VERB' ELSE tt.pos END AS pos
				FROM text_tokens tt
				JOIN texts t ON t.id = tt.text_id
				WHERE t.language = $1 AND ($2::uuid IS NULL OR tt.id > $2::uuid)
				ORDER BY tt.id LIMIT $3
			), resolved AS (
				SELECT batch.id,
				       COALESCE(lxf.pos_share * lf.frequency, lf.frequency, 0) AS frequency,
				       COALESCE(lxf.rank, lf.rank, 0) AS rank
				FROM batch
				LEFT JOIN lemma_frequencies lf ON lf.language = batch.language AND lf.lemma = batch.lemma
				LEFT JOIN lexeme_frequencies lxf ON lxf.language = batch.language
				  AND lxf.lemma = batch.lemma AND lxf.pos = batch.pos
			), changed AS (
				UPDATE text_tokens tt SET frequency = resolved.frequency,
				       frequency_rank = resolved.rank
				FROM resolved WHERE tt.id = resolved.id
				RETURNING tt.id
			)
			SELECT (SELECT id FROM batch ORDER BY id DESC LIMIT 1),
			       (SELECT count(*) FROM changed)`,
			*language, cursor, batchSize).Scan(&last, &updated)
		if err != nil {
			log.Fatalf("backfill token frequencies: %v", err)
		}
		if !last.Valid {
			break
		}
		cursor = last
		total += updated
		log.Printf("backfilled %d token frequencies for language=%q", total, *language)
	}
	log.Printf("frequency backfill complete: %d tokens for language=%q", total, *language)
}
