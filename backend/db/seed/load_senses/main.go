// load_senses is a one-off loader that seeds the lemma_senses table from
// data/es_lemma_senses.csv (built offline by
// analyzer/scripts/build_sense_dict.py). Run manually after schema
// migrations are applied and whenever the CSV is rebuilt:
//
//	DATABASE_URL=... go run ./db/seed/load_senses
package main

import (
	"context"
	"encoding/csv"
	"log"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sukhmai/language-tutor/internal/postgres"
)

const language = "es"

const batchSize = 1000

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}

	csvPath := "../data/es_lemma_senses.csv"
	if len(os.Args) > 1 {
		csvPath = os.Args[1]
	}

	f, err := os.Open(csvPath)
	if err != nil {
		log.Fatalf("open %s: %v", csvPath, err)
	}
	defer f.Close()

	reader := csv.NewReader(f)
	if _, err := reader.Read(); err != nil { // header
		log.Fatalf("read header: %v", err)
	}

	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	// Full refresh rather than upsert-only: a lemma's sense count can
	// shrink between runs (e.g. a closed-class override collapsing several
	// kaikki-derived senses down to one), which would otherwise leave
	// stale higher-rank rows behind that upserting alone never removes.
	if _, err := pool.Exec(ctx, "DELETE FROM lemma_senses WHERE language = $1", language); err != nil {
		log.Fatalf("clear existing lemma senses: %v", err)
	}

	batch := &pgx.Batch{}
	total := 0
	flush := func() {
		if batch.Len() == 0 {
			return
		}
		br := pool.SendBatch(ctx, batch)
		for i := 0; i < batch.Len(); i++ {
			if _, err := br.Exec(); err != nil {
				log.Fatalf("upsert lemma sense: %v", err)
			}
		}
		if err := br.Close(); err != nil {
			log.Fatalf("close batch: %v", err)
		}
		batch = &pgx.Batch{}
	}

	for {
		record, err := reader.Read()
		if err != nil {
			break // EOF or malformed trailing line
		}
		if len(record) != 4 {
			continue
		}
		lemma, pos := record[0], record[1]
		senseRank, err := strconv.Atoi(record[2])
		if err != nil {
			continue
		}
		translation := record[3]

		batch.Queue(
			`INSERT INTO lemma_senses (language, lemma, pos, sense_rank, translation)
			 VALUES ($1, $2, $3, $4, $5)
			 ON CONFLICT (language, lemma, pos, sense_rank) DO UPDATE SET translation = EXCLUDED.translation`,
			language, lemma, pos, senseRank, translation,
		)
		total++

		if batch.Len() >= batchSize {
			flush()
		}
	}
	flush()

	log.Printf("seeded %d lemma senses for language=%q", total, language)
}
