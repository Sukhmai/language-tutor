// load_lexeme_frequencies is a one-off loader that seeds the
// lexeme_frequencies table from data/es_lexeme_freq.csv (built offline by
// analyzer/scripts/build_lexeme_freq_dict.py). Run manually after schema
// migrations are applied and whenever the CSV is rebuilt:
//
//	DATABASE_URL=... go run ./db/seed/load_lexeme_frequencies
//
// The CSV holds only (lemma, pos, pos_share) -- a distribution. Absolute
// lexeme frequency is lemma_frequencies.frequency * pos_share, so rank is
// derived here in one ordered pass rather than being carried in the file.
//
// Unlike load_senses, this never deletes rows it does not replace: rows for
// lemmas dropped from a later CSV are cleared for this language up front,
// but nothing here cascades into user data.
package main

import (
	"context"
	"encoding/csv"
	"log"
	"os"
	"strconv"
	"strings"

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

	csvPath := "../data/es_lexeme_freq.csv"
	if len(os.Args) > 1 {
		csvPath = os.Args[1]
	}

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
	if strings.Join(header, ",") != "lemma,pos,pos_share" {
		log.Fatalf("%s has an unexpected format; regenerate it with analyzer/scripts/build_lexeme_freq_dict.py", csvPath)
	}

	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	// A rebuilt CSV can drop a (lemma, pos) that fell below the sampling
	// floor; upserting alone would leave the stale split behind.
	if _, err := pool.Exec(ctx, `DELETE FROM lexeme_frequencies WHERE language = $1`, language); err != nil {
		log.Fatalf("clear existing lexeme frequencies: %v", err)
	}

	batch := &pgx.Batch{}
	total := 0
	skipped := 0
	flush := func() {
		if batch.Len() == 0 {
			return
		}
		br := pool.SendBatch(ctx, batch)
		for i := 0; i < batch.Len(); i++ {
			if _, err := br.Exec(); err != nil {
				log.Fatalf("insert lexeme frequency: %v", err)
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
		if len(record) != 3 {
			continue
		}
		lemma, pos := record[0], record[1]
		posShare, err := strconv.ParseFloat(record[2], 64)
		if err != nil {
			continue
		}

		// rank is filled in below; a lemma absent from lemma_frequencies
		// would violate the FK, so skip rather than abort the whole load.
		batch.Queue(
			`INSERT INTO lexeme_frequencies (language, lemma, pos, pos_share, rank)
			 SELECT $1, $2, $3, $4, 0
			 WHERE EXISTS (SELECT 1 FROM lemma_frequencies WHERE language = $1 AND lemma = $2)
			 ON CONFLICT (language, lemma, pos) DO UPDATE SET pos_share = EXCLUDED.pos_share`,
			language, lemma, pos, posShare,
		)
		total++

		if batch.Len() >= batchSize {
			flush()
		}
	}
	flush()

	var inserted int64
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM lexeme_frequencies WHERE language = $1`, language,
	).Scan(&inserted); err != nil {
		log.Fatalf("count loaded rows: %v", err)
	}
	skipped = total - int(inserted)

	// Dense rank over the derived magnitude, most frequent first.
	if _, err := pool.Exec(ctx, `
		UPDATE lexeme_frequencies lxf
		SET rank = ranked.rank
		FROM (
			SELECT lxf.lemma, lxf.pos,
			       row_number() OVER (ORDER BY lf.frequency * lxf.pos_share DESC, lxf.lemma, lxf.pos) AS rank
			FROM lexeme_frequencies lxf
			JOIN lemma_frequencies lf ON lf.language = lxf.language AND lf.lemma = lxf.lemma
			WHERE lxf.language = $1
		) ranked
		WHERE lxf.language = $1 AND lxf.lemma = ranked.lemma AND lxf.pos = ranked.pos`,
		language,
	); err != nil {
		log.Fatalf("assign lexeme ranks: %v", err)
	}

	log.Printf("seeded %d lexeme frequencies for language=%q (%d skipped: no lemma_frequencies row)", inserted, language, skipped)
}
