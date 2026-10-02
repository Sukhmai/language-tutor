// load_frequencies is a one-off loader that seeds the lemma_frequencies
// table from data/es_lemma_freq.csv (built offline by
// analyzer/scripts/build_frequency_dict.py). Run manually after schema
// migrations are applied and whenever the CSV is rebuilt:
//
//	DATABASE_URL=... go run ./db/seed/load_frequencies.go
package main

import (
	"context"
	"encoding/csv"
	"io"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/seedcli"
)

const batchSize = 1000

func main() {
	opts, err := seedcli.ParseReference(os.Args[1:], seedcli.LemmaFrequency)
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
	header, err := reader.Read()
	if err != nil {
		log.Fatalf("read header: %v", err)
	}
	if strings.Join(header, ",") != "lemma,frequency" {
		log.Fatalf("%s has an unexpected frequency format", csvPath)
	}

	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		log.Fatalf("begin frequency refresh: %v", err)
	}
	defer tx.Rollback(ctx)

	batch := &pgx.Batch{}
	total := 0
	rank := int32(0)
	flush := func() {
		if batch.Len() == 0 {
			return
		}
		br := tx.SendBatch(ctx, batch)
		for i := 0; i < batch.Len(); i++ {
			if _, err := br.Exec(); err != nil {
				log.Fatalf("upsert lemma frequency: %v", err)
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
			log.Fatalf("read frequency row: %v", err)
		}
		if len(record) != 2 {
			log.Fatalf("frequency row %d has %d columns, want 2", total+1, len(record))
		}
		lemma := record[0]
		frequency, err := strconv.ParseFloat(record[1], 64)
		if err != nil {
			log.Fatalf("parse frequency for %q: %v", lemma, err)
		}

		rank++
		batch.Queue(
			`INSERT INTO lemma_frequencies (language, lemma, frequency, rank)
			 VALUES ($1, $2, $3, $4)
			 ON CONFLICT (language, lemma) DO UPDATE SET frequency = EXCLUDED.frequency, rank = EXCLUDED.rank`,
			language, lemma, frequency, rank,
		)
		total++

		if batch.Len() >= batchSize {
			flush()
		}
	}
	flush()
	if total == 0 {
		log.Fatal("frequency artifact has no data rows")
	}
	if err := tx.Commit(ctx); err != nil {
		log.Fatalf("commit frequency refresh: %v", err)
	}

	log.Printf("seeded %d lemma frequencies for language=%q", total, language)
}
