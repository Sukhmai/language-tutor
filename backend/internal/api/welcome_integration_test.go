package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/db"
	userv1 "github.com/sukhmai/language-tutor/internal/gen/user/v1"
	"github.com/sukhmai/language-tutor/internal/welcome"
)

func welcomeTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WELCOME_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set WELCOME_TEST_DATABASE_URL for isolated PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "welcome_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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

func installWelcomeFixture(t *testing.T, pool *pgxpool.Pool, audio bool) *db.WelcomeLesson {
	t.Helper()
	ctx := context.Background()
	q := db.New(pool)
	user, err := q.CreateUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := q.CreateThread(ctx, db.CreateThreadParams{UserID: user.ID, Kind: "text", Language: "es", TargetLanguage: "en"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := q.CreateText(ctx, db.CreateTextParams{UserID: user.ID, ThreadID: thread.ID, Content: "Hola.", Language: "es", TargetLanguage: "en", Source: "paste"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
 UPDATE texts SET analyzed_at=NOW(), translated_at=NOW(), transcript_formatted_at=NOW(), transcript_downloaded_at=NOW() WHERE id=$1;
 `, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	lexemes, err := q.UpsertLexemes(ctx, db.UpsertLexemesParams{Language: "es", Lemmas: []string{"hola"}, Poses: []string{"INTJ"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range []db.InsertTextTokenParams{
		{TextID: row.ID, Position: 0, Surface: "Hola", Lemma: "hola", Pos: "INTJ", Translation: "Hello", LexemeID: lexemes[0].ID, StartOffset: 0, EndOffset: 4, AltTranslations: []string{}},
		{TextID: row.ID, Position: 1, Surface: ".", Lemma: ".", Pos: "PUNCT", StartOffset: 4, EndOffset: 5, AltTranslations: []string{}},
	} {
		if err := q.InsertTextToken(ctx, tok); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.ReplaceTextSentenceTranslations(ctx, db.ReplaceTextSentenceTranslationsParams{TextID: row.ID, Sentences: []byte(`[{"position":0,"source_start_offset":0,"source_end_offset":5,"token_start":0,"token_end":1,"source_text":"Hola.","translation":"Hello."}]`)}); err != nil {
		t.Fatal(err)
	}
	var assetID pgtype.UUID
	if audio {
		asset, err := q.CreateAudioAsset(ctx, db.CreateAudioAssetParams{StorageProvider: "r2", StorageKey: "test/" + uuid.NewString(), ContentType: "audio/mpeg", ByteSize: 1, Sha256: "test"})
		if err != nil {
			t.Fatal(err)
		}
		assetID = asset.ID
		track, err := q.CreateTextAudioTrack(ctx, db.CreateTextAudioTrackParams{TextID: row.ID, AudioAssetID: asset.ID, Language: "es"})
		if err != nil {
			t.Fatal(err)
		}
		if err := q.SetTextAudioTrackWaveform(ctx, db.SetTextAudioTrackWaveformParams{
			ID: track.ID, WaveformPeaks: []byte{76, 128},
			WaveformPeakHz: pgtype.Int4{Int32: 10, Valid: true},
		}); err != nil {
			t.Fatal(err)
		}
		tokens, err := q.GetTextTokens(ctx, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := q.InsertTextTokenAudioTiming(ctx, db.InsertTextTokenAudioTimingParams{TrackID: track.ID, TextTokenID: tokens[0].ID, StartMillis: 100, EndMillis: 700, Confidence: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, "UPDATE texts SET url='https://www.youtube.com/watch?v=dQw4w9WgXcQ' WHERE id=$1", row.ID); err != nil {
			t.Fatal(err)
		}
	}
	payload, err := q.SnapshotWelcomeText(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := welcome.Validate(payload); err != nil {
		t.Fatal(err)
	}
	lesson, err := q.InsertWelcomeLesson(ctx, db.InsertWelcomeLessonParams{Version: welcome.Version, Title: welcome.Title, Language: "es", TargetLanguage: "en", Payload: payload, AudioAssetID: assetID})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.ActivateWelcomeLesson(ctx, lesson.ID); err != nil {
		t.Fatal(err)
	}
	// The published snapshot must survive later changes to its preparation draft.
	if err := q.UpdateTextContent(ctx, db.UpdateTextContentParams{ID: row.ID, Content: "Changed draft"}); err != nil {
		t.Fatal(err)
	}
	return lesson
}

func TestWelcomeFirstVisitAndOAuth(t *testing.T) {
	pool := welcomeTestPool(t)
	ctx := context.Background()
	q := db.New(pool)
	h := &UserHandler{pool: pool, db: q}
	// Missing lesson preserves the ordinary first-visit flow.
	bare, err := h.CreateUser(ctx, connect.NewRequest(&userv1.CreateUserRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	var bareID pgtype.UUID
	bareID.Scan(bare.Msg.UserId)
	active, err := q.GetActiveCourse(ctx, bareID)
	if err != nil || active.Language != "es" || active.TargetLanguage != "en" {
		t.Fatalf("new guest active course = %#v, err %v", active, err)
	}
	threads, err := q.ListThreads(ctx, db.ListThreadsParams{UserID: bareID, PageSize: 50})
	if err != nil || len(threads) != 0 {
		t.Fatalf("unconfigured welcome: %v %v", threads, err)
	}
	installWelcomeFixture(t, pool, false)
	create := func() (pgtype.UUID, *db.Text) {
		t.Helper()
		resp, err := h.CreateUser(ctx, connect.NewRequest(&userv1.CreateUserRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		var id pgtype.UUID
		id.Scan(resp.Msg.UserId)
		threads, err := q.ListThreads(ctx, db.ListThreadsParams{UserID: id, PageSize: 50})
		if err != nil || len(threads) != 1 {
			t.Fatalf("first response has no thread: %v %v", threads, err)
		}
		row, err := q.GetSourceTextForThread(ctx, db.GetSourceTextForThreadParams{ThreadID: threads[0].ID, UserID: id})
		if err != nil {
			t.Fatal(err)
		}
		tokens, err := q.GetTextTokens(ctx, row.ID)
		if err != nil || len(tokens) != 2 || tokens[0].Translation != "Hello" || row.Content != "Hola." || !row.AnalyzedAt.Valid || !row.TranslatedAt.Valid || row.Url.Valid {
			t.Fatalf("not SSR ready: %#v %v", row, err)
		}
		return id, row
	}
	userID, first := create()
	secondID, second := create()
	if first.ID == second.ID {
		t.Fatal("shared learner text")
	}
	a, _ := q.GetTextTokens(ctx, first.ID)
	b, _ := q.GetTextTokens(ctx, second.ID)
	if a[0].ID == b[0].ID || a[0].LexemeID != b[0].LexemeID {
		t.Fatal("token identity isolation failed")
	}
	if _, err := q.GetText(ctx, db.GetTextParams{ID: first.ID, UserID: secondID}); err != pgx.ErrNoRows {
		t.Fatal("cross-user read permitted")
	}
	upgraded, err := h.UpsertOAuthUser(ctx, connect.NewRequest(&userv1.UpsertOAuthUserRequest{Provider: "google", Subject: "upgrade", ProfileJson: `{"sub":"upgrade"}`, ExistingUserId: userID.String()}))
	if err != nil || upgraded.Msg.Created {
		t.Fatalf("upgrade: %v", err)
	}
	threads, err = q.ListThreads(ctx, db.ListThreadsParams{UserID: userID, PageSize: 50})
	if err != nil || len(threads) != 1 {
		t.Fatal("upgrade duplicated lesson")
	}
	direct, err := h.UpsertOAuthUser(ctx, connect.NewRequest(&userv1.UpsertOAuthUserRequest{Provider: "google", Subject: "direct", ProfileJson: `{"sub":"direct"}`}))
	if err != nil || !direct.Msg.Created {
		t.Fatalf("direct signup: %v", err)
	}
	var directID pgtype.UUID
	directID.Scan(direct.Msg.UserId)
	threads, err = q.ListThreads(ctx, db.ListThreadsParams{UserID: directID, PageSize: 50})
	if err != nil || len(threads) != 1 {
		t.Fatal("direct signup missed lesson")
	}
}

func TestWelcomeProvisionFailureRollsBackUser(t *testing.T) {
	pool := welcomeTestPool(t)
	ctx := context.Background()
	q := db.New(pool)
	installWelcomeFixture(t, pool, false)
	// Force a database error after the user, claim and thread have been inserted.
	if _, err := pool.Exec(ctx, `ALTER TABLE texts ADD CONSTRAINT reject_welcome_test CHECK (source <> 'youtube')`); err != nil {
		t.Fatal(err)
	}
	var before, after int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	h := &UserHandler{pool: pool, db: q}
	if _, err := h.CreateUser(ctx, connect.NewRequest(&userv1.CreateUserRequest{})); err == nil {
		t.Fatal("expected failed provisioning")
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&after); err != nil || before != after {
		t.Fatalf("partial user committed: before=%d after=%d err=%v", before, after, err)
	}
	var claims int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM welcome_provisions`).Scan(&claims); err != nil || claims != 0 {
		t.Fatalf("partial claim committed: %d %v", claims, err)
	}
}

func TestWelcomeConcurrentProvisionAndAudio(t *testing.T) {
	pool := welcomeTestPool(t)
	ctx := context.Background()
	q := db.New(pool)
	lesson := installWelcomeFixture(t, pool, true)
	user, err := q.CreateUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan *welcome.Result, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tx, err := pool.Begin(ctx)
			if err != nil {
				errs <- err
				return
			}
			defer tx.Rollback(ctx)
			r, err := welcome.Provision(ctx, q.WithTx(tx), user.ID, "es", "en")
			if err == nil {
				err = tx.Commit(ctx)
			}
			results <- r
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var installed *welcome.Result
	count := 0
	for r := range results {
		if r != nil {
			installed = r
			count++
		}
	}
	if count != 1 {
		t.Fatalf("provisioned %d copies", count)
	}
	track, err := q.GetTextAudioTrack(ctx, installed.TextID)
	if err != nil || track.AudioAssetID != lesson.AudioAssetID {
		t.Fatalf("audio copy: %v", err)
	}
	timings, err := q.GetTextTranscriptTiming(ctx, db.GetTextTranscriptTimingParams{ID: installed.TextID, UserID: user.ID})
	if err != nil || len(timings) != 1 || timings[0].StartMillis != 100 {
		t.Fatalf("timing remap: %v %v", timings, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE welcome_lessons SET title='mutated' WHERE id=$1", lesson.ID); err == nil {
		t.Fatal("published lesson mutated")
	}
	if _, err := pool.Exec(ctx, "DELETE FROM texts WHERE id=$1", installed.TextID); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	result, err := welcome.Provision(ctx, q.WithTx(tx), user.ID, "es", "en")
	if err != nil || result != nil {
		t.Fatal("deleted lesson recreated")
	}
}
