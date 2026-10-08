package text

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/db"
)

// rehomeTestPool mirrors the isolated-schema harness in
// internal/api/welcome_integration_test.go: a throwaway schema in the given
// database, migrated from db/migrations and dropped afterwards.
func rehomeTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEXT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEXT_TEST_DATABASE_URL for isolated PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "text_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
		admin.Close(ctx)
	})
	paths, err := filepath.Glob("../../db/migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		up := strings.SplitN(string(b), "-- +goose Down", 2)[0]
		if _, err := pool.Exec(ctx, up); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	return pool
}

// seedVideo creates a Spanish-course video thread with an audio track, the
// state fetchDiarizedTranscript leaves behind just before it re-homes.
func seedVideo(t *testing.T, q *db.Queries) (*db.Text, *db.TextAudioTrack) {
	t.Helper()
	ctx := context.Background()
	user, err := q.CreateUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := q.CreateThread(ctx, db.CreateThreadParams{UserID: user.ID, Kind: "text", Language: "es", TargetLanguage: "en"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := q.CreateText(ctx, db.CreateTextParams{
		UserID: user.ID, ThreadID: thread.ID, Language: "es", TargetLanguage: "en",
		Source: "youtube", Url: pgtype.Text{String: "https://youtu.be/abcdefghijk", Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	asset, err := q.CreateAudioAsset(ctx, db.CreateAudioAssetParams{
		StorageProvider: "r2", StorageKey: "texts/" + row.ID.String() + "/audio", ContentType: "audio/mp4", ByteSize: 1, Sha256: "x",
	})
	if err != nil {
		t.Fatal(err)
	}
	track, err := q.CreateTextAudioTrack(ctx, db.CreateTextAudioTrackParams{TextID: row.ID, AudioAssetID: asset.ID, Language: "es"})
	if err != nil {
		t.Fatal(err)
	}
	return row, track
}

func TestRehomeToDetectedLanguage(t *testing.T) {
	pool := rehomeTestPool(t)
	ctx := context.Background()
	q := db.New(pool)

	assertCourse := func(t *testing.T, row *db.Text, track *db.TextAudioTrack, language, target string) {
		t.Helper()
		stored, err := q.GetTextByID(ctx, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		thread, err := q.GetThreadByID(ctx, db.GetThreadByIDParams{ID: row.ThreadID, UserID: row.UserID})
		if err != nil {
			t.Fatal(err)
		}
		audio, err := q.GetTextAudioTrack(ctx, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.Language != language || stored.TargetLanguage != target ||
			thread.Language != language || thread.TargetLanguage != target || audio.Language != language {
			t.Fatalf("stored course text=%s>%s thread=%s>%s audio=%s, want %s>%s everywhere",
				stored.Language, stored.TargetLanguage, thread.Language, thread.TargetLanguage, audio.Language, language, target)
		}
	}

	t.Run("moves thread, text and audio to the detected course", func(t *testing.T) {
		row, track := seedVideo(t, q)
		h := &Handlers{queries: q}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		from, err := h.rehomeToDetectedLanguage(ctx, q.WithTx(tx), row, &track.ID, "en")
		if err != nil {
			t.Fatal(err)
		}
		if from != "es" || row.Language != "en" || row.TargetLanguage != "es" {
			t.Fatalf("from=%q row=%s>%s, want es and en>es", from, row.Language, row.TargetLanguage)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		assertCourse(t, row, track, "en", "es")
	})

	t.Run("leaves the course alone when nothing differs", func(t *testing.T) {
		for name, tc := range map[string]struct {
			detected  string
			preparing bool
		}{
			"same language":      {detected: "es"},
			"no detection":       {detected: ""},
			"operator preparing": {detected: "en", preparing: true},
			"unsupported":        {detected: "fr"},
		} {
			t.Run(name, func(t *testing.T) {
				row, track := seedVideo(t, q)
				h := &Handlers{queries: q, preparing: tc.preparing}
				from, err := h.rehomeToDetectedLanguage(ctx, q, row, &track.ID, tc.detected)
				if err != nil || from != "" {
					t.Fatalf("from=%q err=%v, want no-op", from, err)
				}
				assertCourse(t, row, track, "es", "en")
			})
		}
	})

	t.Run("rolls back with the caller's transaction", func(t *testing.T) {
		row, track := seedVideo(t, q)
		h := &Handlers{queries: q}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.rehomeToDetectedLanguage(ctx, q.WithTx(tx), row, &track.ID, "en"); err != nil {
			t.Fatal(err)
		}
		if err := tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		assertCourse(t, row, track, "es", "en")
	})
}
