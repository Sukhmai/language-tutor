package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/languages"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/text"
	"github.com/sukhmai/language-tutor/internal/welcome"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

// derive installs a gloss variant of an existing welcome lesson: the same
// video, transcript, audio, timings and excerpts, with token glosses and
// sentence translations regenerated in another language. The source lesson is
// cloned into an operator-owned scratch draft, only the translate stage is
// re-run, and the result is snapshotted as a new immutable version. The audio
// asset is shared with the source, not copied.
func derive(sourceVersion, version, target string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if version == "" || version == sourceVersion {
		return errors.New("--version must name the new variant and differ from --derive-from")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" || os.Getenv("ANTHROPIC_API_KEY") == "" {
		return errors.New("DATABASE_URL and ANTHROPIC_API_KEY are required")
	}
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, "SELECT pg_advisory_lock(782139451)"); err != nil {
		return err
	}
	defer conn.Exec(context.Background(), "SELECT pg_advisory_unlock(782139451)")
	q := db.New(pool)

	source, err := q.GetWelcomeLesson(ctx, sourceVersion)
	if err != nil {
		return fmt.Errorf("source lesson %q: %w", sourceVersion, err)
	}
	if !languages.IsSupported(source.Language, target) || target == source.TargetLanguage {
		return fmt.Errorf("cannot derive %s->%s from %s->%s", source.Language, target, source.Language, source.TargetLanguage)
	}
	if _, err := q.GetWelcomeLesson(ctx, version); err == nil {
		return fmt.Errorf("version %q already exists; choose a new version", version)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	id, err := cloneDraft(ctx, pool, q, source, target)
	if err != nil {
		return err
	}
	fmt.Println("Translating internal draft text:", id.String(), "->", target)
	model := os.Getenv("ANTHROPIC_MODEL")
	if model == "" {
		model = "claude-haiku-4-5"
	}
	h := text.NewHandlers(pool, text.NewAnalyzerClient(os.Getenv("ANALYZER_URL")), text.NewAnthropicTranslatorClient(os.Getenv("ANTHROPIC_API_KEY"), model), nil, nil, youtube.NewClient(), nil, nil, nil)
	if err := h.PrepareDictionaryGlosses(ctx, id.String()); err != nil {
		return fmt.Errorf("dictionary glosses for draft %s: %w", id.String(), err)
	}
	if err := h.PrepareTranslation(ctx, id.String()); err != nil {
		return fmt.Errorf("translate draft %s: %w", id.String(), err)
	}

	tokens, err := q.GetTextTokens(ctx, id)
	if err != nil {
		return err
	}
	quality := assessGlosses(tokens)
	fmt.Println(quality.String())
	if err := quality.Err(); err != nil {
		return fmt.Errorf("draft %s glosses are not good enough, nothing installed: %w", id.String(), err)
	}

	payload, err := q.SnapshotWelcomeText(ctx, id)
	if err != nil {
		return err
	}
	if err = welcome.Validate(payload); err != nil {
		return fmt.Errorf("draft %s is not ready: %w", id.String(), err)
	}
	var p struct {
		Text struct {
			Content, Language, URL string
			Target                 string `json:"target_language"`
		}
		Track *struct {
			Asset pgtype.UUID `json:"audio_asset_id"`
		}
	}
	if err = json.Unmarshal(payload, &p); err != nil {
		return err
	}
	var want struct{ Text struct{ Content, URL string } }
	if err = json.Unmarshal(source.Payload, &want); err != nil {
		return err
	}
	if p.Text.Content != want.Text.Content || p.Text.URL != want.Text.URL || p.Text.Language != source.Language || p.Text.Target != target {
		return errors.New("variant must keep the source transcript and video and only change the gloss language")
	}
	var asset pgtype.UUID
	if p.Track != nil {
		asset = p.Track.Asset
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	qt := q.WithTx(tx)
	lesson, err := qt.InsertWelcomeLesson(ctx, db.InsertWelcomeLessonParams{Version: version, Language: source.Language, TargetLanguage: target, Title: source.Title, Payload: payload, AudioAssetID: asset})
	if err != nil {
		return err
	}
	if err = qt.DeactivateWelcomeLessons(ctx, db.DeactivateWelcomeLessonsParams{Language: source.Language, TargetLanguage: target}); err != nil {
		return err
	}
	if err = qt.ActivateWelcomeLesson(ctx, lesson.ID); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Println("Active welcome lesson:", version)
	return nil
}

// cloneDraft copies the source lesson into a scratch user's thread and text,
// filed under the target gloss language with the old glosses cleared.
func cloneDraft(ctx context.Context, pool *pgxpool.Pool, q *db.Queries, source *db.WelcomeLesson, target string) (pgtype.UUID, error) {
	var id pgtype.UUID
	tx, err := pool.Begin(ctx)
	if err != nil {
		return id, err
	}
	defer tx.Rollback(ctx)
	qt := q.WithTx(tx)
	user, err := qt.CreateUser(ctx)
	if err != nil {
		return id, err
	}
	thread, err := qt.CreateThread(ctx, db.CreateThreadParams{UserID: user.ID, Kind: "text", Language: source.Language, TargetLanguage: target})
	if err != nil {
		return id, err
	}
	row, err := qt.CloneWelcomeText(ctx, db.CloneWelcomeTextParams{UserID: user.ID, ThreadID: thread.ID, Payload: source.Payload})
	if err != nil {
		return id, err
	}
	if err = qt.SetTextCourse(ctx, db.SetTextCourseParams{ID: row.ID, Language: source.Language, TargetLanguage: target}); err != nil {
		return id, err
	}
	steps := []func() error{
		func() error {
			return qt.CloneWelcomeTokens(ctx, db.CloneWelcomeTokensParams{TextID: row.ID, Payload: source.Payload})
		},
		func() error { return qt.ClearTextTokenGlosses(ctx, row.ID) },
		func() error {
			return qt.CloneWelcomeAudio(ctx, db.CloneWelcomeAudioParams{TextID: row.ID, Payload: source.Payload})
		},
		func() error {
			return qt.CloneWelcomeTimings(ctx, db.CloneWelcomeTimingsParams{TextID: row.ID, Payload: source.Payload})
		},
		func() error {
			return qt.CloneWelcomeExcerpts(ctx, db.CloneWelcomeExcerptsParams{TextID: row.ID, Payload: source.Payload})
		},
	}
	for _, step := range steps {
		if err = step(); err != nil {
			return id, err
		}
	}
	return row.ID, tx.Commit(ctx)
}
