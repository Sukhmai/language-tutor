// load_probe_lexemes is a one-off loader that seeds the dedicated Yes/No
// probe population from data/es_probe_lexemes.csv (built offline by
// analyzer/scripts/build_probe_lexicon.py). Run it after frequencies and
// senses have been seeded, and before regenerating/loading pseudowords:
//
//	DATABASE_URL=... go run ./db/seed/load_probe_lexemes [-language en] [-file path]
package main

import (
	"context"
	"encoding/csv"
	"io"
	"log"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/seedcli"
)

const batchSize = 1000

func main() {
	opts, err := seedcli.ParseReference(os.Args[1:], seedcli.ProbeLexemes)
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

	// Full refresh keeps eligibility and dense rank in lockstep with the
	// offline lexical build; an upsert-only loader could retain removed names.
	if _, err := pool.Exec(ctx, "DELETE FROM probe_lexemes WHERE language = $1", language); err != nil {
		log.Fatalf("clear existing probe lexemes: %v", err)
	}

	batch := &pgx.Batch{}
	total := 0
	previousRank := 0
	flush := func() {
		if batch.Len() == 0 {
			return
		}
		br := pool.SendBatch(ctx, batch)
		for i := 0; i < batch.Len(); i++ {
			if _, err := br.Exec(); err != nil {
				log.Fatalf("insert probe lexeme: %v", err)
			}
		}
		if err := br.Close(); err != nil {
			log.Fatalf("close batch: %v", err)
		}
		batch = &pgx.Batch{}
	}

	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatalf("read %s: %v", csvPath, err)
		}
		if len(record) != 2 {
			log.Fatalf("invalid row in %s: expected lemma,rank", csvPath)
		}
		rank, err := strconv.Atoi(record[1])
		if err != nil || rank != previousRank+1 {
			log.Fatalf("invalid non-contiguous probe rank %q after %d", record[1], previousRank)
		}

		batch.Queue(
			`INSERT INTO probe_lexemes (language, lemma, rank) VALUES ($1, $2, $3)`,
			language, record[0], rank,
		)
		total++
		previousRank = rank

		if batch.Len() >= batchSize {
			flush()
		}
	}
	flush()

	log.Printf("seeded %d probe lexemes for language=%q", total, language)
}
