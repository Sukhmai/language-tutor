// prune_guests deletes guest users that never did anything.
//
// Until lazy guest creation shipped, hooks.server.ts created a user (plus a
// cloned welcome lesson) for every cookieless request, so crawlers and link
// previews left thousands of users behind. Every table that references users
// cascades on delete, so removing the users row removes the whole copy.
//
// A user is pruned only when all of these hold:
//   - older than --older-than (default 7 days, the session lifetime);
//   - no row in any table that references users, except the bookkeeping the
//     guest flow creates itself (user_active_course, welcome_provisions) and
//     threads/texts, which are checked separately below. The table list is
//     read from the catalog, so a table added later counts as activity
//     without touching this file;
//   - its only thread and text, if any, are the provisioned welcome lesson;
//   - no live session in Redis points at it (a browser holding that cookie
//     would otherwise be left with a user that no longer exists).
//
// It is a dry run unless --apply is given. REDIS_URL is required even for a
// dry run: without the session check the numbers would be wrong.
//
//	DATABASE_URL=... REDIS_URL=... go run ./db/seed/prune_guests
//	DATABASE_URL=... REDIS_URL=... go run ./db/seed/prune_guests --apply
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/sukhmai/language-tutor/internal/postgres"
)

// Tables that reference users but are not evidence of activity. threads and
// texts are handled by the welcome-lesson rule instead of a plain existence
// check, since every guest legitimately owns the provisioned copy.
var bookkeeping = map[string]bool{
	"user_active_course": true,
	"welcome_provisions": true,
	"threads":            true,
	"texts":              true,
}

const sessionPrefix = "session:" // keep in step with frontend/src/lib/server/session.ts

func main() {
	olderThan := flag.Duration("older-than", 7*24*time.Hour, "only prune users created at least this long ago")
	apply := flag.Bool("apply", false, "delete; without it, report what would be deleted")
	batchSize := flag.Int("batch", 500, "users deleted per transaction")
	flag.Parse()

	dsn, redisURL := os.Getenv("DATABASE_URL"), os.Getenv("REDIS_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	if redisURL == "" {
		log.Fatal("REDIS_URL is not set (needed to protect users with a live session)")
	}
	if *batchSize < 1 {
		log.Fatal("--batch must be at least 1")
	}

	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()
	redisOpts, err := redis.ParseURL(redisURL)
	if err != nil {
		log.Fatalf("redis url: %v", err)
	}
	rdb := redis.NewClient(redisOpts)
	defer rdb.Close()

	activity, err := activityTables(ctx, pool)
	if err != nil {
		log.Fatalf("discover activity tables: %v", err)
	}
	log.Printf("activity tables (%d): %s", len(activity), strings.Join(activity, ", "))
	untouched := untouchedPredicate(activity)

	var total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&total); err != nil {
		log.Fatalf("count users: %v", err)
	}
	cutoff := time.Now().Add(-*olderThan)
	candidates, err := listCandidates(ctx, pool, untouched, cutoff)
	if err != nil {
		log.Fatalf("list candidates: %v", err)
	}

	live, err := liveSessionUsers(ctx, rdb)
	if err != nil {
		log.Fatalf("scan sessions: %v", err)
	}
	var doomed []pgtype.UUID
	var protected int
	for _, id := range candidates {
		if live[uuidString(id)] {
			protected++
			continue
		}
		doomed = append(doomed, id)
	}

	log.Printf("users: %d total, %d untouched and older than %s, %d protected by a live session, %d to delete",
		total, len(candidates), *olderThan, protected, len(doomed))
	if !*apply {
		log.Print("dry run: nothing deleted (pass --apply to delete)")
		return
	}

	var deleted int64
	for start := 0; start < len(doomed); start += *batchSize {
		batch := doomed[start:min(start+*batchSize, len(doomed))]
		n, err := deleteBatch(ctx, pool, untouched, batch)
		if err != nil {
			log.Fatalf("delete batch at %d (%d deleted so far): %v", start, deleted, err)
		}
		deleted += n
		log.Printf("deleted %d/%d", deleted, len(doomed))
	}
	log.Printf("done: %d users deleted (%d skipped because they became active or vanished since listing). Run VACUUM (ANALYZE) on the large tables.",
		deleted, int64(len(doomed))-deleted)
}

// activityTables lists every table with a foreign key to users, minus the
// bookkeeping ones, as "table.column" pairs sorted for stable output.
func activityTables(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	rows, err := pool.Query(ctx, `
SELECT c.conrelid::regclass::text, a.attname
FROM pg_constraint c
JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
WHERE c.contype = 'f' AND c.confrelid = 'users'::regclass`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return nil, err
		}
		if bookkeeping[strings.Trim(table, `"`)] {
			continue
		}
		out = append(out, table+"."+column)
	}
	sort.Strings(out)
	return out, rows.Err()
}

// untouchedPredicate is a WHERE fragment over `users u` that is true for a
// user with no activity. It is used both to list candidates and, again, in
// the DELETE, so a user who acts between the two is left alone.
func untouchedPredicate(activity []string) string {
	var clauses []string
	for _, tc := range activity {
		i := strings.LastIndex(tc, ".")
		table := tc[:i]
		column := pgx.Identifier{tc[i+1:]}.Sanitize()
		// table came from regclass::text, which already quotes when needed.
		clauses = append(clauses, fmt.Sprintf("NOT EXISTS (SELECT 1 FROM %s x WHERE x.%s = u.id)", table, column))
	}
	// Anything the user owns beyond the provisioned lesson is their own content.
	clauses = append(clauses,
		`NOT EXISTS (SELECT 1 FROM texts t WHERE t.user_id = u.id
			AND NOT EXISTS (SELECT 1 FROM welcome_provisions p WHERE p.user_id = u.id AND p.text_id = t.id))`,
		`NOT EXISTS (SELECT 1 FROM threads th WHERE th.user_id = u.id
			AND NOT EXISTS (SELECT 1 FROM texts t JOIN welcome_provisions p ON p.text_id = t.id AND p.user_id = u.id
				WHERE t.thread_id = th.id))`,
	)
	return strings.Join(clauses, "\n AND ")
}

func listCandidates(ctx context.Context, pool *pgxpool.Pool, untouched string, cutoff time.Time) ([]pgtype.UUID, error) {
	rows, err := pool.Query(ctx, "SELECT u.id FROM users u WHERE u.created_at < $1 AND "+untouched+" ORDER BY u.created_at", cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []pgtype.UUID
	for rows.Next() {
		var id pgtype.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func deleteBatch(ctx context.Context, pool *pgxpool.Pool, untouched string, ids []pgtype.UUID) (int64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	tag, err := tx.Exec(ctx, "DELETE FROM users u WHERE u.id = ANY($1) AND "+untouched, ids)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}

// liveSessionUsers is the set of user ids that some unexpired session points
// at. Sessions are keyed by an opaque id, so the user is only in the value.
func liveSessionUsers(ctx context.Context, rdb *redis.Client) (map[string]bool, error) {
	live := map[string]bool{}
	var cursor uint64
	for {
		keys, next, err := rdb.Scan(ctx, cursor, sessionPrefix+"*", 1000).Result()
		if err != nil {
			return nil, err
		}
		if len(keys) > 0 {
			values, err := rdb.MGet(ctx, keys...).Result()
			if err != nil {
				return nil, err
			}
			for _, v := range values {
				raw, ok := v.(string)
				if !ok {
					continue // expired between SCAN and MGET
				}
				var s struct {
					UserID string `json:"userId"`
				}
				if json.Unmarshal([]byte(raw), &s) == nil && s.UserID != "" {
					live[s.UserID] = true
				}
			}
		}
		if cursor = next; cursor == 0 {
			return live, nil
		}
	}
}

func uuidString(id pgtype.UUID) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", id.Bytes[0:4], id.Bytes[4:6], id.Bytes[6:8], id.Bytes[8:10], id.Bytes[10:16])
}
