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
	"io"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/seedcli"
)

const batchSize = 1000

type lexemeRow struct {
	lemma, pos string
	share      float64
	magnitude  float64
	rank       int32
}

func rankedRows(rows []lexemeRow, lemmaFrequency map[string]float64) ([]lexemeRow, int) {
	ranked := make([]lexemeRow, 0, len(rows))
	skipped := 0
	for _, row := range rows {
		frequency, ok := lemmaFrequency[row.lemma]
		if !ok {
			skipped++
			continue
		}
		row.magnitude = frequency * row.share
		ranked = append(ranked, row)
	}
	sort.Slice(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.magnitude != b.magnitude {
			return a.magnitude > b.magnitude
		}
		if a.lemma != b.lemma {
			return a.lemma < b.lemma
		}
		return a.pos < b.pos
	})
	for i := range ranked {
		ranked[i].rank = int32(i + 1)
	}
	return ranked, skipped
}

func main() {
	opts, err := seedcli.ParseReference(os.Args[1:], seedcli.LexemeFrequency)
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
	if strings.Join(header, ",") != "lemma,pos,pos_share" {
		log.Fatalf("%s has an unexpected format; regenerate it with analyzer/scripts/build_lexeme_freq_dict.py", csvPath)
	}

	input := make([]lexemeRow, 0, 50000)
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatalf("read lexeme frequency row: %v", err)
		}
		if len(record) != 3 {
			log.Fatalf("lexeme frequency row %d has %d columns, want 3", len(input)+1, len(record))
		}
		lemma, pos := record[0], record[1]
		posShare, err := strconv.ParseFloat(record[2], 64)
		if err != nil {
			log.Fatalf("parse POS share for %s/%s: %v", lemma, pos, err)
		}

		input = append(input, lexemeRow{lemma: lemma, pos: pos, share: posShare})
	}
	if len(input) == 0 {
		log.Fatal("lexeme frequency artifact has no data rows")
	}

	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		log.Fatalf("begin lexeme frequency refresh: %v", err)
	}
	defer tx.Rollback(ctx)

	frequencyRows, err := tx.Query(ctx, `SELECT lemma, frequency FROM lemma_frequencies WHERE language = $1`, language)
	if err != nil {
		log.Fatalf("get lemma frequencies: %v", err)
	}
	frequencies := make(map[string]float64)
	for frequencyRows.Next() {
		var lemma string
		var frequency float64
		if err := frequencyRows.Scan(&lemma, &frequency); err != nil {
			log.Fatalf("scan lemma frequency: %v", err)
		}
		frequencies[lemma] = frequency
	}
	if err := frequencyRows.Err(); err != nil {
		log.Fatalf("read lemma frequencies: %v", err)
	}
	frequencyRows.Close()
	ranked, skipped := rankedRows(input, frequencies)
	if len(ranked) == 0 {
		log.Fatal("no lexeme rows match loaded lemma frequencies")
	}

	// A rebuilt CSV can drop a (lemma, pos) that fell below the sampling
	// floor; clear only this language, then insert pre-ranked rows atomically.
	if _, err := tx.Exec(ctx, `DELETE FROM lexeme_frequencies WHERE language = $1`, language); err != nil {
		log.Fatalf("clear existing lexeme frequencies: %v", err)
	}
	batch := &pgx.Batch{}
	flush := func() {
		if batch.Len() == 0 {
			return
		}
		br := tx.SendBatch(ctx, batch)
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
	for _, row := range ranked {
		batch.Queue(
			`INSERT INTO lexeme_frequencies (language, lemma, pos, pos_share, rank)
			 VALUES ($1, $2, $3, $4, $5)`,
			language, row.lemma, row.pos, row.share, row.rank,
		)
		if batch.Len() >= batchSize {
			flush()
		}
	}
	flush()
	if err := tx.Commit(ctx); err != nil {
		log.Fatalf("commit lexeme frequency refresh: %v", err)
	}

	log.Printf("seeded %d lexeme frequencies for language=%q (%d skipped: no lemma_frequencies row)", len(ranked), language, skipped)
}
