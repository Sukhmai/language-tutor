// load_senses is a one-off loader that seeds the lemma_senses table from
// data/es_lemma_senses.csv (built offline by
// analyzer/scripts/build_sense_dict.py). Run manually after schema
// migrations are applied and whenever the CSV is rebuilt:
//
//	DATABASE_URL=... go run ./db/seed/load_senses
package main

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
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
const parkedRankOffset = 1_000_000

func main() {
	opts, err := seedcli.ParseReference(os.Args[1:], seedcli.LemmaSenses)
	if err != nil {
		log.Fatal(err)
	}
	language, targetLanguage := opts.Language, opts.TargetLanguage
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
	if strings.Join(header, ",") != "lemma,pos,sense_rank,translation,is_primary_lemma" {
		log.Fatalf("%s has an old sense format; regenerate it with analyzer/scripts/build_sense_dict.py", csvPath)
	}

	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		log.Fatalf("begin refresh: %v", err)
	}
	defer tx.Rollback(ctx)

	// Preserve lexeme UUIDs: deleting lexemes cascades into user_words,
	// word_contexts, and review history. Park existing dictionary ranks while
	// the desired inventory is reconciled, matching unchanged meanings by
	// normalized gloss so a reordered sense keeps its UUID.
	// A lexeme is shared by all translation targets for its source language.
	// Keep an established primary POS when another target already uses it;
	// otherwise a later pair's CSV can silently change assessment eligibility.
	// A source with only this target may still update its primary POS on refresh.
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE prior_shared_primary ON COMMIT DROP AS
		SELECT DISTINCT ON (l.lemma) l.lemma, l.pos
		FROM lexemes l
		WHERE l.language = $1 AND l.is_primary_lemma
		  AND EXISTS (
			SELECT 1 FROM lexeme_senses s
			WHERE s.lexeme_id = l.id AND s.target_language <> $2
			  AND s.source = 'dictionary' AND s.status = 'canonical'
		  )
		ORDER BY l.lemma, l.pos`, language, targetLanguage); err != nil {
		log.Fatalf("snapshot shared primary flags: %v", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE lexemes SET is_primary_lemma = FALSE WHERE language = $1`, language); err != nil {
		log.Fatalf("clear primary flags: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE lexeme_senses s
		SET sense_rank = s.sense_rank + $2
		FROM lexemes l
		WHERE l.id = s.lexeme_id AND l.language = $1
		  AND s.target_language = $3 AND s.source = 'dictionary'`,
		language, parkedRankOffset, targetLanguage); err != nil {
		log.Fatalf("park existing dictionary ranks: %v", err)
	}

	batch := &pgx.Batch{}
	batchLabels := make([]string, 0, batchSize)
	total := 0
	flush := func() {
		if batch.Len() == 0 {
			return
		}
		br := tx.SendBatch(ctx, batch)
		for i := 0; i < batch.Len(); i++ {
			if _, err := br.Exec(); err != nil {
				log.Fatalf("upsert lemma sense %s: %v", batchLabels[i], err)
			}
		}
		if err := br.Close(); err != nil {
			log.Fatalf("close batch: %v", err)
		}
		batch = &pgx.Batch{}
		batchLabels = batchLabels[:0]
	}

	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatalf("read sense row: %v", err)
		}
		if len(record) != 5 {
			log.Fatalf("sense row %d has %d columns, want 5", total+1, len(record))
		}
		lemma, pos := record[0], record[1]
		senseRank, err := strconv.Atoi(record[2])
		if err != nil {
			log.Fatalf("parse sense rank for %s/%s: %v", lemma, pos, err)
		}
		translation := record[3]
		primary, err := strconv.ParseBool(record[4])
		if err != nil {
			log.Fatalf("parse primary flag for %s/%s: %v", lemma, pos, err)
		}
		senseKey := stableSenseKey(language, targetLanguage, lemma, pos, translation)

		batch.Queue(
			`WITH lexeme AS (
				INSERT INTO lexemes (language, lemma, pos, is_primary_lemma)
				VALUES ($1, $2, $3, $4)
				ON CONFLICT (language, lemma, pos) DO UPDATE
				SET is_primary_lemma = lexemes.is_primary_lemma OR EXCLUDED.is_primary_lemma
				RETURNING id
			), parked_provisional AS (
				-- Keep historical sense IDs referenced by saved words and contexts.
				-- Retire them from new analysis once dictionary coverage exists.
				UPDATE lexeme_senses s
				SET sense_rank = s.sense_rank + $8 * 2, status = 'rejected'
				FROM lexeme
				WHERE s.lexeme_id = lexeme.id AND s.target_language = $9
				  AND s.source = 'llm' AND s.status = 'provisional'
				  AND s.sense_rank < $8
				RETURNING s.id
			), matched AS (
				UPDATE lexeme_senses s
				SET target_language = $9, sense_key = $5, sense_rank = $6, translation = $7,
				    source = 'dictionary', status = 'canonical'
				FROM lexeme
				WHERE s.id = (
				  SELECT existing.id
				  FROM lexeme_senses existing
				  WHERE existing.lexeme_id = lexeme.id
				    AND existing.target_language = $9
				    AND existing.source = 'dictionary'
				    AND existing.sense_rank > $8
				    AND (
				      lower(btrim(existing.translation)) = lower(btrim($7))
				      OR lower(btrim($7)) LIKE lower(btrim(existing.translation)) || ' (%)'
				    )
				  ORDER BY existing.sense_rank
				  LIMIT 1
				)
				RETURNING s.id
			)
			INSERT INTO lexeme_senses (lexeme_id, target_language, sense_key, sense_rank, translation, source, status)
			SELECT id, $9, $5, $6, $7, 'dictionary', 'canonical' FROM lexeme
			WHERE NOT EXISTS (SELECT 1 FROM matched)
			  AND (SELECT count(*) FROM parked_provisional) >= 0
			ON CONFLICT (sense_key) DO UPDATE SET
				sense_key = EXCLUDED.sense_key,
				sense_rank = EXCLUDED.sense_rank,
				translation = EXCLUDED.translation,
				source = 'dictionary',
				status = 'canonical'`,
			language, lemma, pos, primary, senseKey, senseRank, translation, parkedRankOffset, targetLanguage,
		)
		batchLabels = append(batchLabels, fmt.Sprintf("%s/%s rank %d (%q)", lemma, pos, senseRank, translation))
		total++

		if batch.Len() >= batchSize {
			flush()
		}
	}
	flush()
	if total == 0 {
		log.Fatal("sense artifact has no data rows")
	}

	// Anything still parked was removed by the new artifact. Deleting a sense
	// sets historical sense FKs to NULL but leaves lexemes and learner data
	// intact. Probe-created words have no introducing occurrence, so move their
	// prompt snapshot to the refreshed primary definition.
	if _, err := tx.Exec(ctx, `
		DELETE FROM lexeme_senses s
		USING lexemes l
		WHERE l.id = s.lexeme_id AND l.language = $1 AND s.target_language = $3
		  AND s.source = 'dictionary' AND s.sense_rank > $2`, language, parkedRankOffset, targetLanguage); err != nil {
		log.Fatalf("remove stale dictionary senses: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE lexemes l SET is_primary_lemma = FALSE
		FROM prior_shared_primary p
		WHERE l.language = $1 AND l.lemma = p.lemma`, language); err != nil {
		log.Fatalf("clear replaced primary flags: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE lexemes l SET is_primary_lemma = TRUE
		FROM prior_shared_primary p
		WHERE l.language = $1 AND l.lemma = p.lemma AND l.pos = p.pos
		  AND EXISTS (
			SELECT 1 FROM lexeme_senses s
			WHERE s.lexeme_id = l.id AND s.source = 'dictionary'
			  AND s.status = 'canonical'
		  )`, language); err != nil {
		log.Fatalf("restore shared primary flags: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE user_words uw
		SET lexeme_sense_id = primary_sense.id,
		    translation = primary_sense.translation
		FROM user_word_sources uws, lexeme_senses primary_sense
		WHERE uws.user_word_id = uw.id AND uws.source = 'probe'
		  AND uw.language = $2
		  AND uw.target_language = $1
		  AND primary_sense.lexeme_id = uw.lexeme_id
		  AND primary_sense.target_language = $1
		  AND primary_sense.source = 'dictionary'
		  AND primary_sense.status = 'canonical'
		  AND primary_sense.sense_rank = 1`, targetLanguage, language); err != nil {
		log.Fatalf("refresh probe word definitions: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		log.Fatalf("commit refresh: %v", err)
	}

	log.Printf("seeded %d lemma senses for language=%q", total, language)
}

func stableSenseKey(language, targetLanguage, lemma, pos, translation string) string {
	normalized := strings.ToLower(strings.Join(strings.Fields(translation), " "))
	digest := sha256.Sum256([]byte(strings.Join([]string{language, targetLanguage, lemma, pos, normalized}, "\x00")))
	return fmt.Sprintf("dictionary:%s:%s:%x", language, targetLanguage, digest[:16])
}
