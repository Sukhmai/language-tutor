// Package welcome installs immutable, precomputed lessons without provider calls
// or background jobs on the first-visit path.
package welcome

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

// The one welcome video is English; every other language is a gloss set
// derived from it (see cmd/prepare_welcome --derive-from).
//
//go:embed transcript.en.txt
var Transcript string

const Version = "welcome-en-es-v3"
const VideoURL = "https://youtu.be/fgCufrNCqNk"
const Title = "Welcome to Amari"
const Language = "en"
const TargetLanguage = "es"

type Result struct {
	TextID, ThreadID                  pgtype.UUID
	Version, Language, TargetLanguage string
}

// Provision must run in the caller's transaction. A claim survives deletion of
// the learner's text, so a dismissed lesson is never silently recreated.
func Provision(ctx context.Context, q *db.Queries, userID pgtype.UUID, language, target string) (*Result, error) {
	lesson, err := q.GetActiveWelcomeLesson(ctx, db.GetActiveWelcomeLessonParams{Language: language, TargetLanguage: target})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err = q.ClaimWelcomeProvision(ctx, db.ClaimWelcomeProvisionParams{
		UserID: userID, Language: language, TargetLanguage: target, LessonID: lesson.ID,
	}); errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	thread, err := q.CreateThread(ctx, db.CreateThreadParams{UserID: userID, Kind: "text", Language: language, TargetLanguage: target})
	if err != nil {
		return nil, err
	}
	if err = q.SetThreadTitle(ctx, db.SetThreadTitleParams{ID: thread.ID, Title: pgtype.Text{String: lesson.Title, Valid: true}}); err != nil {
		return nil, err
	}
	row, err := q.CloneWelcomeText(ctx, db.CloneWelcomeTextParams{UserID: userID, ThreadID: thread.ID, Payload: lesson.Payload})
	if err != nil {
		return nil, err
	}
	if err = q.CloneWelcomeTokens(ctx, db.CloneWelcomeTokensParams{TextID: row.ID, Payload: lesson.Payload}); err != nil {
		return nil, err
	}
	if err = q.CloneWelcomeSentences(ctx, db.CloneWelcomeSentencesParams{TextID: row.ID, Payload: lesson.Payload}); err != nil {
		return nil, err
	}
	if err = q.CloneWelcomeAudio(ctx, db.CloneWelcomeAudioParams{TextID: row.ID, Payload: lesson.Payload}); err != nil {
		return nil, err
	}
	if err = q.CloneWelcomeTimings(ctx, db.CloneWelcomeTimingsParams{TextID: row.ID, Payload: lesson.Payload}); err != nil {
		return nil, err
	}
	if err = q.CloneWelcomeExcerpts(ctx, db.CloneWelcomeExcerptsParams{TextID: row.ID, Payload: lesson.Payload}); err != nil {
		return nil, err
	}
	if err = q.CompleteWelcomeProvision(ctx, db.CompleteWelcomeProvisionParams{
		UserID: userID, Language: language, TargetLanguage: target, TextID: row.ID,
	}); err != nil {
		return nil, err
	}
	return &Result{row.ID, thread.ID, lesson.Version, language, target}, nil
}

// Validate allows transcript-only lessons deliberately. If a video is supplied,
// require audio and full lexical timing coverage before publishing that version.
func Validate(payload []byte) error {
	var p struct {
		Text struct {
			Content, Language string
			Target            string  `json:"target_language"`
			URL               string  `json:"url"`
			Analyzed          *string `json:"analyzed_at"`
			Translated        *string `json:"translated_at"`
		}
		Tokens []struct {
			Position                         int
			Surface, Lemma, POS, Translation string
			Lexeme                           string `json:"lexeme_id"`
			Start                            int    `json:"start_offset"`
			End                              int    `json:"end_offset"`
		}
		Sentences []struct {
			Position    int
			Start       int    `json:"source_start_offset"`
			End         int    `json:"source_end_offset"`
			First       int    `json:"token_start"`
			Last        int    `json:"token_end"`
			Source      string `json:"source_text"`
			Translation string
		}
		Track *struct {
			Asset         string `json:"audio_asset_id"`
			WaveformPeaks string `json:"waveform_peaks"`
			WaveformHz    int    `json:"waveform_peak_hz"`
		}
		Timings []struct {
			Position int
			Start    int `json:"start_millis"`
			End      int `json:"end_millis"`
		}
		Excerpts []struct {
			Start int `json:"token_start"`
			End   int `json:"token_end"`
		}
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	if p.Text.Language == "" || p.Text.Target == "" || p.Text.Analyzed == nil || p.Text.Translated == nil || len(p.Tokens) == 0 || len(p.Sentences) == 0 {
		return errors.New("lesson needs language, analysis, tokens and sentence translations")
	}
	runes := []rune(p.Text.Content)
	covered := make([]bool, len(runes))
	previous := 0
	for i, t := range p.Tokens {
		if t.Position != i || t.Start < previous || t.End <= t.Start || t.End > len(runes) || string(runes[t.Start:t.End]) != t.Surface {
			return fmt.Errorf("invalid token span at position %d", i)
		}
		previous = t.End
		for j := t.Start; j < t.End; j++ {
			covered[j] = true
		}
		if t.POS != "PUNCT" && (t.Lexeme == "" || t.Lemma == "" || strings.TrimSpace(t.Translation) == "" || t.Translation == "…") {
			return fmt.Errorf("incomplete token enrichment at position %d", i)
		}
	}
	for i, r := range runes {
		if !unicode.IsSpace(r) && !covered[i] {
			return fmt.Errorf("unanalyzed character at offset %d", i)
		}
	}
	translated := make([]bool, len(p.Tokens))
	for i, s := range p.Sentences {
		if s.Position != i || s.Start < 0 || s.End <= s.Start || s.End > len(runes) || s.First < 0 || s.Last < s.First || s.Last >= len(p.Tokens) || strings.TrimSpace(s.Translation) == "" || s.Translation == "…" || string(runes[s.Start:s.End]) != s.Source {
			return fmt.Errorf("invalid sentence translation at position %d", i)
		}
		for j := s.First; j <= s.Last; j++ {
			if p.Tokens[j].Start < s.Start || p.Tokens[j].End > s.End {
				return fmt.Errorf("sentence/token span mismatch at %d", i)
			}
			translated[j] = true
		}
	}
	for i, t := range p.Tokens {
		if t.POS != "PUNCT" && !translated[i] {
			return fmt.Errorf("missing sentence translation for token %d", i)
		}
	}
	if p.Text.URL != "" {
		if _, err := youtube.ExtractVideoID(p.Text.URL); err != nil {
			return err
		}
		if p.Track == nil || p.Track.Asset == "" {
			return errors.New("video lesson needs stored audio")
		}
		if p.Track.WaveformPeaks == "" || p.Track.WaveformHz <= 0 {
			return errors.New("video lesson needs waveform peaks")
		}
		aligned := make(map[int]bool)
		lastStart := -1
		for _, t := range p.Timings {
			if t.Position < 0 || t.Position >= len(p.Tokens) || aligned[t.Position] || t.Start < 0 || t.Start < lastStart || t.End <= t.Start {
				return errors.New("invalid audio timings")
			}
			aligned[t.Position] = true
			lastStart = t.Start
		}
		for _, t := range p.Tokens {
			if t.POS != "PUNCT" && !aligned[t.Position] {
				return fmt.Errorf("missing audio timing for token %d", t.Position)
			}
		}
		if len(p.Excerpts) == 0 {
			return errors.New("video lesson needs a planned excerpt set")
		}
		for _, e := range p.Excerpts {
			if e.Start < 0 || e.End < e.Start || e.End >= len(p.Tokens) {
				return errors.New("invalid excerpt range")
			}
		}
	}
	return nil
}
