// plan_excerpts freezes the practice excerpt plan for YouTube texts that have
// none: videos that predate video_excerpts, and welcome-lesson copies cloned
// from a payload that carried no plan (welcome-es-en-v2/v3).
//
// It calls the same videopractice.PlanExcerpts the worker's text:plan_excerpts
// stage uses, one transaction per text, so it is idempotent and safe to
// re-run: a planned text is skipped, and a text whose analysis, translation or
// alignment is unfinished is left for its pipeline stage. Run manually:
//
//	DATABASE_URL=... go run ./db/seed/plan_excerpts
package main

import (
	"context"
	"log"
	"os"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/videopractice"
)

func main() {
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

	rows, err := pool.Query(ctx, `SELECT id FROM texts
WHERE source = 'youtube' AND excerpts_planned_at IS NULL AND analyzed_at IS NOT NULL
ORDER BY created_at`)
	if err != nil {
		log.Fatalf("list unplanned texts: %v", err)
	}
	var ids []pgtype.UUID
	for rows.Next() {
		var id pgtype.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			log.Fatalf("scan: %v", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		log.Fatalf("list unplanned texts: %v", err)
	}
	log.Printf("%d unplanned analyzed video texts", len(ids))

	var planned, skipped, failed int
	for _, id := range ids {
		ok, err := videopractice.PlanExcerpts(ctx, pool, id)
		switch {
		case err != nil:
			failed++
			log.Printf("text %x: %v", id.Bytes, err)
		case ok:
			planned++
		default:
			skipped++
		}
	}
	log.Printf("done: %d planned, %d skipped (not ready), %d failed", planned, skipped, failed)
	if failed > 0 {
		os.Exit(1)
	}
}
