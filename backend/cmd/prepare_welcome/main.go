// prepare_welcome analyzes the reviewed script once and installs an active,
// immutable snapshot. Supply a fully processed source text for a later video version.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/joho/godotenv"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/text"
	"github.com/sukhmai/language-tutor/internal/videopractice"
	"github.com/sukhmai/language-tutor/internal/welcome"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

func main() {
	version := flag.String("version", welcome.Version, "immutable lesson version")
	source := flag.String("source-text", "", "optional fully prepared video text UUID in this database")
	script := flag.String("transcript", "", "reviewed UTF-8 transcript; defaults to the embedded Spanish script")
	language := flag.String("language", welcome.Language, "content language")
	target := flag.String("target-language", welcome.TargetLanguage, "translation language")
	videoURL := flag.String("video-url", welcome.VideoURL, "welcome video URL; empty for transcript-only preparation")
	deriveFrom := flag.String("derive-from", "", "existing lesson version to re-gloss into --target-language (same video, new gloss language)")
	flag.Parse()
	_ = godotenv.Load()
	if *deriveFrom != "" {
		if err := derive(*deriveFrom, *version, *target); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := run(*version, *source, *script, *language, *target, *videoURL); err != nil {
		log.Fatal(err)
	}
}

func run(version, source, script, language, target, videoURL string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if strings.TrimSpace(version) == "" {
		return errors.New("version is required")
	}
	if videoURL != "" {
		if _, err := youtube.ExtractVideoID(videoURL); err != nil {
			return err
		}
	}
	content := strings.TrimSpace(welcome.Transcript)
	if script != "" {
		b, err := os.ReadFile(script)
		if err != nil {
			return err
		}
		content = strings.TrimSpace(string(b))
	}
	if script == "" && language != welcome.Language {
		return errors.New("provide --transcript for another content language")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	// Serialize operator preparation, including concurrent runs of the same version.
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
	if existing, err := q.GetWelcomeLesson(ctx, version); err == nil {
		var p struct{ Text struct{ Content, URL string } }
		if err := json.Unmarshal(existing.Payload, &p); err != nil {
			return err
		}
		if p.Text.Content != content || p.Text.URL != videoURL || existing.Language != language || existing.TargetLanguage != target {
			return errors.New("version already exists with different content; choose a new version")
		}
		if source != "" {
			return errors.New("version already exists; use a new version when importing video")
		}
		if existing.Active {
			fmt.Println("Welcome lesson already active:", version)
			return nil
		}
		return errors.New("version already exists but is inactive; choose a new version")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var id pgtype.UUID
	if source != "" {
		if err := id.Scan(source); err != nil {
			return err
		}
		row, err := q.GetTextByID(ctx, id)
		if err != nil {
			return err
		}
		if row.Content != content || row.Language != language || row.TargetLanguage != target {
			return errors.New("source text must exactly match the reviewed transcript and language pair")
		}
	} else {
		var store media.Store
		var transcriber text.AudioTranscriber
		if videoURL != "" {
			config := media.ConfigFromEnv(os.Getenv)
			if !config.Enabled() || os.Getenv("ASSEMBLYAI_API_KEY") == "" {
				return errors.New("video preparation requires R2 and ASSEMBLYAI_API_KEY")
			}
			store, err = media.NewR2Store(ctx, config)
			if err != nil {
				return err
			}
			transcriber = text.NewAssemblyAITranscriber(os.Getenv("ASSEMBLYAI_API_KEY"))
		}
		if os.Getenv("ANALYZER_URL") == "" || os.Getenv("ANTHROPIC_API_KEY") == "" {
			return errors.New("ANALYZER_URL and ANTHROPIC_API_KEY are required for preparation")
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		qt := q.WithTx(tx)
		user, err := qt.CreateUser(ctx)
		if err != nil {
			return err
		}
		thread, err := qt.CreateThread(ctx, db.CreateThreadParams{UserID: user.ID, Kind: "text", Language: language, TargetLanguage: target})
		if err != nil {
			return err
		}
		kind := "paste"
		if videoURL != "" {
			kind = "youtube"
		}
		row, err := qt.CreateText(ctx, db.CreateTextParams{UserID: user.ID, ThreadID: thread.ID, Content: content, Language: language, TargetLanguage: target, Source: kind, Url: pgtype.Text{String: videoURL, Valid: videoURL != ""}})
		if err != nil {
			return err
		}
		if err = qt.MarkTextTranscriptDownloaded(ctx, row.ID); err != nil {
			return err
		}
		if err = qt.MarkTextTranscriptFormatted(ctx, row.ID); err != nil {
			return err
		}
		if err = tx.Commit(ctx); err != nil {
			return err
		}
		id = row.ID
		fmt.Println("Preparing internal draft text:", id.String())
		model := os.Getenv("ANTHROPIC_MODEL")
		if model == "" {
			model = "claude-haiku-4-5"
		}
		h := text.NewHandlers(pool, text.NewAnalyzerClient(os.Getenv("ANALYZER_URL")), text.NewAnthropicTranslatorClient(os.Getenv("ANTHROPIC_API_KEY"), model), nil, transcriber, youtube.NewClient(), store, nil, nil)
		if videoURL != "" {
			err = h.PrepareVideo(ctx, id, content)
		} else {
			err = h.Prepare(ctx, id.String())
		}
		if err != nil {
			return fmt.Errorf("prepare draft %s: %w", id.String(), err)
		}
	}
	// One statement captures a consistent snapshot even if the source later changes.
	if err := correctWelcomeNameTiming(ctx, q, id); err != nil {
		return err
	}
	// Preparation mode skips the queued plan stage, so freeze the excerpt plan
	// here (idempotent; no-ops once planned) for the snapshot to carry.
	if videoURL != "" {
		if _, err := videopractice.PlanExcerpts(ctx, pool, id); err != nil {
			return fmt.Errorf("plan excerpts for draft %s: %w", id.String(), err)
		}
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
	if p.Text.Content != content || p.Text.Language != language || p.Text.Target != target || p.Text.URL != videoURL {
		return errors.New("snapshot must match the reviewed transcript and language pair")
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
	lesson, err := qt.InsertWelcomeLesson(ctx, db.InsertWelcomeLessonParams{Version: version, Language: language, TargetLanguage: target, Title: welcome.Title, Payload: payload, AudioAssetID: asset})
	if err != nil {
		return err
	}
	if err = qt.DeactivateWelcomeLessons(ctx, db.DeactivateWelcomeLessonsParams{Language: language, TargetLanguage: target}); err != nil {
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

// This recording's ASR has rendered the founder's name as "Sukhme" and
// "Sufman". Use the provider word between "llamo" and "y" only when the
// reviewed script has "Sukhmai" in that exact position. Preserve the raw ASR
// word and its acoustic boundaries. Do not apply this to other recordings.
// nameAnchors locates the reviewed name in a recording: its token position, the
// ASR word position that mis-recognized it, and the neighbouring words that must
// match on both sides before the provider word's timing is reused.
type nameAnchors struct {
	token, word    int
	before, after  string
	tokenAfterSurf string // reviewed token following the name; "" skips the check
}

var nameCorrections = map[string]nameAnchors{
	"ntTsSyefIvc": {token: 9, word: 8, before: "llamo", after: "y", tokenAfterSurf: "y"},
	"KLUftsvmVxw": {token: 7, word: 6, before: "is", after: "and"},
	// Same opening line ("Welcome to Amari. My name is Sukhmai, and"), so the name sits at the same positions.
	"9n7bJiuFLZo": {token: 7, word: 6, before: "is", after: "and"},
	"fgCufrNCqNk": {token: 7, word: 6, before: "is", after: "and"},
}

func correctWelcomeNameTiming(ctx context.Context, q *db.Queries, id pgtype.UUID) error {
	row, err := q.GetTextByID(ctx, id)
	if err != nil {
		return err
	}
	if !row.Url.Valid {
		return nil
	}
	videoID, err := youtube.ExtractVideoID(row.Url.String)
	if err != nil {
		return nil
	}
	a, ok := nameCorrections[videoID]
	if !ok {
		return nil
	}
	track, err := q.GetTextAudioTrack(ctx, id)
	if err != nil {
		return err
	}
	tokens, err := q.GetTextTokens(ctx, id)
	if err != nil {
		return err
	}
	words, err := q.GetAudioTranscriptWords(ctx, track.ID)
	if err != nil {
		return err
	}
	t, w := a.token, a.word
	if len(tokens) <= t+2 || len(words) <= w+1 ||
		!strings.EqualFold(tokens[t-1].Surface, a.before) || tokens[t].Surface != "Sukhmai" ||
		(a.tokenAfterSurf != "" && !strings.EqualFold(tokens[t+1].Surface, a.tokenAfterSurf)) ||
		!strings.EqualFold(words[w-1].Surface, a.before) || !strings.EqualFold(words[w+1].Surface, a.after) ||
		words[w-1].Position != int32(w-1) || words[w].Position != int32(w) || words[w+1].Position != int32(w+1) ||
		words[w].StartMillis < words[w-1].EndMillis || words[w].EndMillis > words[w+1].StartMillis || words[w].EndMillis <= words[w].StartMillis {
		return nil
	}
	existing, err := q.GetTextTokenAudioTimingsInRange(ctx, db.GetTextTokenAudioTimingsInRangeParams{TextID: id, Position: int32(t), Position_2: int32(t)})
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return nil
	}
	return q.InsertTextTokenAudioTiming(ctx, db.InsertTextTokenAudioTimingParams{
		TrackID: track.ID, TextTokenID: tokens[t].ID, StartMillis: words[w].StartMillis,
		EndMillis: words[w].EndMillis, Confidence: words[w].Confidence,
	})
}
