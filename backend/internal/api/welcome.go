package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/db"
	practicev1 "github.com/sukhmai/language-tutor/internal/gen/practice/v1"
	textv1 "github.com/sukhmai/language-tutor/internal/gen/text/v1"
	welcomev1 "github.com/sukhmai/language-tutor/internal/gen/welcome/v1"
	"github.com/sukhmai/language-tutor/internal/gen/welcome/v1/welcomev1connect"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/videopractice"
	"github.com/sukhmai/language-tutor/internal/welcome"
)

// WelcomeHandler serves the active welcome lesson to visitors who have no
// user yet. It reads the immutable snapshot in welcome_lessons.payload
// directly (the same payload welcome.Provision clones for a new guest), so
// an anonymous first view costs no writes and the reader the visitor sees
// is exactly the lesson they will own once they act. No RPC here is
// authenticated and none touches a user's rows.
type WelcomeHandler struct {
	db    *db.Queries
	media media.Store

	// Lessons are immutable once published, so a parsed payload is cached
	// for the life of the process, keyed by lesson id. Audio playback hits
	// this once per excerpt, and the payload is large.
	parsed sync.Map // map[string]*welcomeLesson
}

var _ welcomev1connect.WelcomeServiceHandler = (*WelcomeHandler)(nil)

// welcomePayload mirrors the jsonb written by db.SnapshotWelcomeText: row
// columns under their database names (to_jsonb of the table rows).
type welcomePayload struct {
	Text struct {
		Content                string  `json:"content"`
		Language               string  `json:"language"`
		TargetLanguage         string  `json:"target_language"`
		Source                 string  `json:"source"`
		URL                    *string `json:"url"`
		AnalyzedAt             *string `json:"analyzed_at"`
		TranslatedAt           *string `json:"translated_at"`
		TranscriptDownloadedAt *string `json:"transcript_downloaded_at"`
		TranscriptFormattedAt  *string `json:"transcript_formatted_at"`
		TranscriptSource       *string `json:"transcript_source"`
		AudioDownloadedAt      *string `json:"audio_downloaded_at"`
		TranscribedAt          *string `json:"transcribed_at"`
		AudioAlignedAt         *string `json:"audio_aligned_at"`
	} `json:"text"`
	Tokens []struct {
		Position        int32    `json:"position"`
		Surface         string   `json:"surface"`
		Lemma           string   `json:"lemma"`
		Pos             string   `json:"pos"`
		Tense           string   `json:"tense"`
		Mood            string   `json:"mood"`
		Person          string   `json:"person"`
		Number          string   `json:"number"`
		Frequency       float64  `json:"frequency"`
		FrequencyRank   int32    `json:"frequency_rank"`
		Translation     string   `json:"translation"`
		AltTranslations []string `json:"alt_translations"`
		LexemeID        *string  `json:"lexeme_id"`
		LexemeSenseID   *string  `json:"lexeme_sense_id"`
		StartOffset     int32    `json:"start_offset"`
		EndOffset       int32    `json:"end_offset"`
	} `json:"tokens"`
	Sentences []struct {
		Position          int32  `json:"position"`
		SourceStartOffset int32  `json:"source_start_offset"`
		SourceEndOffset   int32  `json:"source_end_offset"`
		TokenStart        int32  `json:"token_start"`
		TokenEnd          int32  `json:"token_end"`
		SourceText        string `json:"source_text"`
		Translation       string `json:"translation"`
		// Absent in payloads snapshotted before alignment existed.
		Chunks json.RawMessage `json:"chunks"`
	} `json:"sentences"`
	Track *struct {
		// bytea comes through to_jsonb as a "\x…" hex string.
		WaveformPeaks  string `json:"waveform_peaks"`
		WaveformPeakHz *int32 `json:"waveform_peak_hz"`
	} `json:"track"`
	Timings []struct {
		Position    int32 `json:"position"`
		StartMillis int32 `json:"start_millis"`
		EndMillis   int32 `json:"end_millis"`
	} `json:"timings"`
	Excerpts []struct {
		TokenStart  int32  `json:"token_start"`
		TokenEnd    int32  `json:"token_end"`
		StartMillis *int32 `json:"start_millis"`
		EndMillis   *int32 `json:"end_millis"`
		HasAudio    bool   `json:"has_audio"`
		Text        string `json:"text"`
		Translation string `json:"translation"`
		Score       int32  `json:"score"`
	} `json:"excerpts"`
}

// welcomeLesson is a lesson row with its payload decoded once.
type welcomeLesson struct {
	row     *db.WelcomeLesson
	payload welcomePayload
	peaks   []byte // whole-track amplitude envelope; nil when absent
	peakHz  int32
}

func (h *WelcomeHandler) load(ctx context.Context, lessonID string) (*welcomeLesson, error) {
	if cached, ok := h.parsed.Load(lessonID); ok {
		return cached.(*welcomeLesson), nil
	}
	id, err := apiutil.ParseUUID(lessonID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid lesson_id"))
	}
	row, err := h.db.GetWelcomeLessonByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("welcome lesson not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return h.decode(row)
}

func (h *WelcomeHandler) decode(row *db.WelcomeLesson) (*welcomeLesson, error) {
	lesson := &welcomeLesson{row: row}
	if err := json.Unmarshal(row.Payload, &lesson.payload); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode welcome payload: %w", err))
	}
	if t := lesson.payload.Track; t != nil && t.WaveformPeakHz != nil && t.WaveformPeaks != "" {
		peaks, err := hex.DecodeString(strings.TrimPrefix(t.WaveformPeaks, `\x`))
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode waveform peaks: %w", err))
		}
		lesson.peaks, lesson.peakHz = peaks, *t.WaveformPeakHz
	}
	h.parsed.Store(row.ID.String(), lesson)
	return lesson, nil
}

func (h *WelcomeHandler) GetWelcomeLesson(ctx context.Context, req *connect.Request[welcomev1.GetWelcomeLessonRequest]) (*connect.Response[welcomev1.GetWelcomeLessonResponse], error) {
	row, err := h.db.GetActiveWelcomeLesson(ctx, db.GetActiveWelcomeLessonParams{
		Language: req.Msg.Language, TargetLanguage: req.Msg.TargetLanguage,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		row, err = h.db.GetActiveWelcomeLesson(ctx, db.GetActiveWelcomeLessonParams{
			Language: welcome.Language, TargetLanguage: welcome.TargetLanguage,
		})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no active welcome lesson"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	lesson, err := h.cached(row)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&welcomev1.GetWelcomeLessonResponse{
		Text:     lesson.text(),
		Excerpts: lesson.excerpts(),
		Version:  row.Version,
		Title:    row.Title,
	}), nil
}

// cached returns the decoded lesson for a freshly fetched row, reusing the
// parsed copy when this id has been seen. Immutability makes id a safe key.
func (h *WelcomeHandler) cached(row *db.WelcomeLesson) (*welcomeLesson, error) {
	if c, ok := h.parsed.Load(row.ID.String()); ok {
		return c.(*welcomeLesson), nil
	}
	return h.decode(row)
}

// text builds the same textv1.Text a signed-in reader gets from GetText, by
// feeding the payload's rows through textRowToProto so the two cannot drift.
func (l *welcomeLesson) text() *textv1.Text {
	p := &l.payload
	row := &db.Text{
		ID:                     l.row.ID,
		Content:                p.Text.Content,
		Language:               p.Text.Language,
		TargetLanguage:         p.Text.TargetLanguage,
		Source:                 p.Text.Source,
		Url:                    optText(p.Text.URL),
		AnalyzedAt:             optTime(p.Text.AnalyzedAt),
		TranslatedAt:           optTime(p.Text.TranslatedAt),
		TranscriptDownloadedAt: optTime(p.Text.TranscriptDownloadedAt),
		TranscriptFormattedAt:  optTime(p.Text.TranscriptFormattedAt),
		TranscriptSource:       optText(p.Text.TranscriptSource),
		AudioDownloadedAt:      optTime(p.Text.AudioDownloadedAt),
		TranscribedAt:          optTime(p.Text.TranscribedAt),
		AudioAlignedAt:         optTime(p.Text.AudioAlignedAt),
		// The lesson is complete by construction (Validate), including its
		// excerpt plan, so the checklist renders fully done.
		ExcerptsPlannedAt: optTime(p.Text.AnalyzedAt),
		CreatedAt:         l.row.CreatedAt,
	}
	tokens := make([]*db.TextToken, len(p.Tokens))
	for i, t := range p.Tokens {
		tokens[i] = &db.TextToken{
			Position: t.Position, Surface: t.Surface, Lemma: t.Lemma, Pos: t.Pos,
			Tense: t.Tense, Mood: t.Mood, Person: t.Person, Number: t.Number,
			Frequency: t.Frequency, FrequencyRank: t.FrequencyRank,
			Translation: t.Translation, AltTranslations: t.AltTranslations,
			LexemeID: optUUID(t.LexemeID), LexemeSenseID: optUUID(t.LexemeSenseID),
			StartOffset: t.StartOffset, EndOffset: t.EndOffset,
		}
	}
	sentences := make([]*db.TextSentenceTranslation, len(p.Sentences))
	for i, s := range p.Sentences {
		sentences[i] = &db.TextSentenceTranslation{
			Position: s.Position, SourceStartOffset: s.SourceStartOffset, SourceEndOffset: s.SourceEndOffset,
			TokenStart: s.TokenStart, TokenEnd: s.TokenEnd, SourceText: s.SourceText, Translation: s.Translation,
			Chunks: s.Chunks,
		}
	}
	return textRowToProto(row, tokens, sentences, false)
}

// excerpts is the lesson's frozen plan in video order, shaped like the
// practice RPC a signed-in reader calls (suggestions only: an anonymous
// visitor has no practice history to order or mark them by).
func (l *welcomeLesson) excerpts() *practicev1.SuggestExcerptsResponse {
	rows := make([]*db.VideoExcerpt, len(l.payload.Excerpts))
	for i, e := range l.payload.Excerpts {
		rows[i] = &db.VideoExcerpt{
			TokenStart: e.TokenStart, TokenEnd: e.TokenEnd, HasAudio: e.HasAudio,
			Text: e.Text, Translation: e.Translation, Score: e.Score,
		}
		if e.StartMillis != nil {
			rows[i].StartMillis = pgtype.Int4{Int32: *e.StartMillis, Valid: true}
		}
		if e.EndMillis != nil {
			rows[i].EndMillis = pgtype.Int4{Int32: *e.EndMillis, Valid: true}
		}
	}
	out := &practicev1.SuggestExcerptsResponse{}
	for _, c := range videopractice.FromRows(rows) {
		out.Suggestions = append(out.Suggestions, excerptProto(c))
	}
	return out
}

func (h *WelcomeHandler) GetWelcomeTiming(ctx context.Context, req *connect.Request[welcomev1.GetWelcomeTimingRequest]) (*connect.Response[welcomev1.GetWelcomeTimingResponse], error) {
	lesson, err := h.load(ctx, req.Msg.LessonId)
	if err != nil {
		return nil, err
	}
	timings := make([]*textv1.TranscriptTiming, len(lesson.payload.Timings))
	for i, t := range lesson.payload.Timings {
		timings[i] = &textv1.TranscriptTiming{Position: t.Position, StartMillis: t.StartMillis, EndMillis: t.EndMillis}
	}
	return connect.NewResponse(&welcomev1.GetWelcomeTimingResponse{Timings: timings}), nil
}

func (h *WelcomeHandler) GetWelcomeAudioPlayback(ctx context.Context, req *connect.Request[welcomev1.GetWelcomeAudioPlaybackRequest]) (*connect.Response[welcomev1.GetWelcomeAudioPlaybackResponse], error) {
	if h.media == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("audio playback is not configured"))
	}
	if req.Msg.TokenStart < 0 || req.Msg.TokenEnd < req.Msg.TokenStart {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a valid token range is required"))
	}
	lesson, err := h.load(ctx, req.Msg.LessonId)
	if err != nil {
		return nil, err
	}

	// Mirror GetTextAudioPlayback: the window spans the aligned tokens in the
	// range. Tokens without a timing (punctuation) simply don't contribute.
	var first, last int32
	found := false
	surface := make(map[int32]string, len(lesson.payload.Tokens))
	for _, t := range lesson.payload.Tokens {
		surface[t.Position] = t.Surface
	}
	for _, t := range lesson.payload.Timings {
		if t.Position < req.Msg.TokenStart || t.Position > req.Msg.TokenEnd {
			continue
		}
		if !found || t.StartMillis < first {
			first = t.StartMillis
		}
		if !found || t.EndMillis > last {
			last = t.EndMillis
		}
		found = true
	}
	if !found {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("audio timing is not available for this passage"))
	}
	audio, err := h.db.GetWelcomeLessonAudio(ctx, lesson.row.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("audio is not available for this lesson"))
	}
	expiresAt := time.Now().Add(10 * time.Minute)
	url, err := h.media.PresignGet(ctx, audio.StorageKey, time.Until(expiresAt))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Neighbour edges for the same gap-aware cut as GetAudioPlayback.
	prevEnd, nextStart := int32(-1), int32(-1)
	for _, t := range lesson.payload.Timings {
		if t.Position < req.Msg.TokenStart {
			prevEnd = max(prevEnd, t.EndMillis)
		} else if t.Position > req.Msg.TokenEnd && (nextStart < 0 || t.StartMillis < nextStart) {
			nextStart = t.StartMillis
		}
	}
	start, end := playbackWindow(first, last, prevEnd, nextStart)
	peaks, peakHz := waveformWindow(lesson.peaks, lesson.peakHz, start, end)

	var words []*textv1.AudioWord
	for _, t := range lesson.payload.Timings {
		if t.Position < req.Msg.TokenStart || t.Position > req.Msg.TokenEnd {
			continue
		}
		words = append(words, &textv1.AudioWord{
			Surface:     surface[t.Position],
			StartMillis: max(t.StartMillis-start, 0),
			EndMillis:   max(t.EndMillis-start, 0),
		})
	}
	return connect.NewResponse(&welcomev1.GetWelcomeAudioPlaybackResponse{
		Url:            url,
		StartMillis:    start,
		EndMillis:      end,
		ContentType:    audio.ContentType,
		ExpiresAt:      expiresAt.UTC().Format(time.RFC3339),
		WaveformPeaks:  peaks,
		WaveformPeakHz: peakHz,
		Words:          words,
	}), nil
}

func optText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

// optTime parses a to_jsonb timestamp ("2026-10-05T20:51:30.638+00:00").
func optTime(s *string) pgtype.Timestamptz {
	if s == nil {
		return pgtype.Timestamptz{}
	}
	t, err := time.Parse(time.RFC3339Nano, *s)
	if err != nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func optUUID(s *string) pgtype.UUID {
	if s == nil {
		return pgtype.UUID{}
	}
	id, err := apiutil.ParseUUID(*s)
	if err != nil {
		return pgtype.UUID{}
	}
	return id
}
