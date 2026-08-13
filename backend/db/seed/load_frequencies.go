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

	csvPath := "../data/es_lemma_freq.csv"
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

	batch := &pgx.Batch{}
	total := 0
	rank := int32(0)
	flush := func() {
		if batch.Len() == 0 {
			return
		}
		br := pool.SendBatch(ctx, batch)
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
		if err != nil {
			break // EOF or malformed trailing line
		}
		if len(record) != 2 {
			continue
		}
		lemma := record[0]
		frequency, err := strconv.ParseFloat(record[1], 64)
		if err != nil {
			continue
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

	log.Printf("seeded %d lemma frequencies for language=%q", total, language)
}
