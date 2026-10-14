// backfill_welcome_chunks fills in the meaning-unit alignment ("bridge mode")
// for welcome lesson payloads whose sentences have none. Payloads published
// before alignment existed, or whose alignment failed validation for some
// sentences, show those sentences whole in the native-language transcript.
//
// For each sentence with empty chunks it asks the translator for a fresh
// translation + alignment (the pipeline's prompt and validator) and, only if
// the alignment validates, replaces that sentence's translation and chunks in
// place. Everything else in the payload (tokens, timings, ids) is untouched.
// This deliberately mutates published lesson rows; copies already provisioned
// to users keep what they were cloned with. Idempotent: sentences that already
// have chunks are skipped, so re-running retries only the failures.
//
//	DATABASE_URL=... ANTHROPIC_API_KEY=... go run ./db/seed/backfill_welcome_chunks [-all] [-version V] [-dry-run]
//
// By default only active lessons are processed. The welcome_payload_immutable
// trigger rejects payload updates, so the write disables that one trigger for
// the duration of its own transaction (it needs table ownership; the trigger
// is back on at commit or rollback, and stays on for every other writer).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/text"
)

const attempts = 3

func main() {
	all := flag.Bool("all", false, "process inactive lesson versions too")
	version := flag.String("version", "", "process only this lesson version")
	dryRun := flag.Bool("dry-run", false, "report what would change without writing")
	flag.Parse()

	dsn := os.Getenv("DATABASE_URL")
	key := os.Getenv("ANTHROPIC_API_KEY")
	if dsn == "" || key == "" {
		log.Fatal("DATABASE_URL and ANTHROPIC_API_KEY are required")
	}
	model := os.Getenv("ANTHROPIC_MODEL")
	if model == "" {
		model = "claude-haiku-4-5"
	}

	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()
	tr := text.NewAnthropicTranslatorClient(key, model)

	rows, err := pool.Query(ctx, `SELECT id::text, version, language, target_language FROM welcome_lessons
WHERE ($1 OR active) AND ($2 = '' OR version = $2) ORDER BY created_at`, *all, *version)
	if err != nil {
		log.Fatalf("list lessons: %v", err)
	}
	type lesson struct{ id, version, language, target string }
	var lessons []lesson
	for rows.Next() {
		var l lesson
		if err := rows.Scan(&l.id, &l.version, &l.language, &l.target); err != nil {
			log.Fatalf("scan: %v", err)
		}
		lessons = append(lessons, l)
	}
	rows.Close()

	for _, l := range lessons {
		var raw []byte
		if err := pool.QueryRow(ctx, `SELECT payload FROM welcome_lessons WHERE id = $1`, l.id).Scan(&raw); err != nil {
			log.Fatalf("%s: load: %v", l.version, err)
		}
		// Decode generically so unknown payload fields survive the round trip.
		var payload map[string]json.RawMessage
		if err := json.Unmarshal(raw, &payload); err != nil {
			log.Fatalf("%s: decode: %v", l.version, err)
		}
		var tokens []struct {
			Position int32  `json:"position"`
			Surface  string `json:"surface"`
			POS      string `json:"pos"`
		}
		var sentences []map[string]json.RawMessage
		if err := json.Unmarshal(payload["tokens"], &tokens); err != nil {
			log.Fatalf("%s: tokens: %v", l.version, err)
		}
		if err := json.Unmarshal(payload["sentences"], &sentences); err != nil {
			log.Fatalf("%s: sentences: %v", l.version, err)
		}

		// pending maps a sentence's index to the model input for it.
		pending := map[int]text.TranslateSentence{}
		for i, s := range sentences {
			var chunks []json.RawMessage
			_ = json.Unmarshal(s["chunks"], &chunks)
			if len(chunks) > 0 {
				continue
			}
			var src string
			var first, last int32
			_ = json.Unmarshal(s["source_text"], &src)
			_ = json.Unmarshal(s["token_start"], &first)
			_ = json.Unmarshal(s["token_end"], &last)
			in := text.TranslateSentence{Position: int32(i), Source: src}
			for _, t := range tokens {
				if t.Position >= first && t.Position <= last && t.POS != "PUNCT" && t.Surface != "" {
					in.Words = append(in.Words, text.TranslateSentenceWord{Position: t.Position, Surface: t.Surface})
				}
			}
			pending[i] = in
		}
		total := len(pending)

		for try := 0; try < attempts && len(pending) > 0; try++ {
			batch := make([]text.TranslateSentence, 0, len(pending))
			for _, in := range pending {
				batch = append(batch, in)
			}
			aligned, err := text.AlignSentences(ctx, tr, batch, l.language, l.target)
			if err != nil {
				log.Printf("%s: attempt %d: %v", l.version, try+1, err)
				continue
			}
			for pos, a := range aligned {
				sentences[pos]["translation"], _ = json.Marshal(a.Translation)
				sentences[pos]["chunks"], _ = json.Marshal(a.Chunks)
				delete(pending, int(pos))
			}
		}
		log.Printf("%s (%s->%s): %d/%d sentences newly aligned, %d still unaligned",
			l.version, l.language, l.target, total-len(pending), total, len(pending))
		if total == len(pending) || *dryRun {
			continue
		}

		if payload["sentences"], err = json.Marshal(sentences); err != nil {
			log.Fatalf("%s: encode sentences: %v", l.version, err)
		}
		out, err := json.Marshal(payload)
		if err != nil {
			log.Fatalf("%s: encode: %v", l.version, err)
		}
		if err := writePayload(ctx, pool, l.id, out); err != nil {
			log.Fatalf("%s: update: %v", l.version, err)
		}
	}
}

func writePayload(ctx context.Context, pool *pgxpool.Pool, id string, payload []byte) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `ALTER TABLE welcome_lessons DISABLE TRIGGER welcome_payload_immutable`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE welcome_lessons SET payload = $2 WHERE id = $1`, id, payload); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE welcome_lessons ENABLE TRIGGER welcome_payload_immutable`); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
