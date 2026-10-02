// load_pseudowords is a one-off loader that seeds the lemma_pseudowords
// table from data/es_lemma_pseudowords.csv (built offline by
// analyzer/scripts/build_pseudoword_dict.py). Run manually after schema
// migrations are applied and whenever the CSV is rebuilt:
//
//	DATABASE_URL=... go run ./db/seed/load_pseudowords [-language en] [-file path]
package main

import (
	"context"
	"encoding/csv"
	"log"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/seedcli"
)

const batchSize = 1000

func main() {
	opts, err := seedcli.ParseReference(os.Args[1:], seedcli.LemmaPseudowords)
	if err != nil {
		log.Fatal(err)
	}
	language := opts.Language
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}

	csvPath := opts.CSVPath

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

	// Full refresh rather than upsert-only: a regenerated CSV can drop
	// forms (e.g. generation params changed), which would otherwise leave
	// stale pseudowords behind that upserting alone never removes.
	if _, err := pool.Exec(ctx, "DELETE FROM lemma_pseudowords WHERE language = $1", language); err != nil {
		log.Fatalf("clear existing lemma pseudowords: %v", err)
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
				log.Fatalf("insert lemma pseudoword: %v", err)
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
		if len(record) != 2 {
			continue
		}
		form := record[0]
		difficulty, err := strconv.ParseFloat(record[1], 64)
		if err != nil {
			continue
		}

		batch.Queue(
			`INSERT INTO lemma_pseudowords (language, form, difficulty)
			 VALUES ($1, $2, $3)
			 ON CONFLICT (language, form) DO UPDATE SET difficulty = EXCLUDED.difficulty`,
			language, form, difficulty,
		)
		total++

		if batch.Len() >= batchSize {
			flush()
		}
	}
	flush()

	log.Printf("seeded %d lemma pseudowords for language=%q", total, language)
}
