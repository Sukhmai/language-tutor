// replan_excerpts repairs the excerpt plan of specific video texts: it re-runs
// token-to-audio alignment with the current aligner, discards the text's
// frozen excerpt plan, and plans it again from the new timings. Use it when a
// text was aligned or planned by an older aligner (for example, excerpts
// stored with has_audio=false because contractions left tokens untimed).
//
// Texts are named explicitly; there is deliberately no "all" mode, since
// re-planning replaces a plan a learner may already be looking at. Ranges the
// learner has practised stay pinned (PlanExcerpts keeps them). Idempotent; if
// planning fails after the reset the text is left unplanned (it reads as still
// processing) and re-running fixes it:
//
//	DATABASE_URL=... go run ./db/seed/replan_excerpts <text-uuid> [<text-uuid> ...]
package main

import (
	"context"
	"errors"
	"log"
	"os"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/text"
	"github.com/sukhmai/language-tutor/internal/videopractice"
)

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	if len(os.Args) < 2 {
		log.Fatal("usage: replan_excerpts <text-uuid> [<text-uuid> ...]")
	}

	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	failed := 0
	for _, arg := range os.Args[1:] {
		var id pgtype.UUID
		if err := id.Scan(arg); err != nil {
			log.Fatalf("invalid text id %q: %v", arg, err)
		}
		if err := replan(ctx, pool, id); err != nil {
			failed++
			log.Printf("text %s: %v", arg, err)
			continue
		}
		var n, withAudio int
		if err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE has_audio) FROM video_excerpts WHERE text_id = $1`, id).Scan(&n, &withAudio); err != nil {
			log.Fatalf("count excerpts: %v", err)
		}
		log.Printf("text %s: %d excerpts planned, %d with audio", arg, n, withAudio)
	}
	if failed > 0 {
		os.Exit(1)
	}
}

func replan(ctx context.Context, pool *pgxpool.Pool, id pgtype.UUID) error {
	if err := text.RealignAudio(ctx, pool, id); err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM video_excerpts WHERE text_id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE texts SET excerpts_planned_at = NULL WHERE id = $1 AND source = 'youtube'`, id); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	planned, err := videopractice.PlanExcerpts(ctx, pool, id)
	if err != nil {
		return err
	}
	if !planned {
		return errors.New("not planned: text is not an analyzed, translated and aligned youtube video")
	}
	return nil
}
