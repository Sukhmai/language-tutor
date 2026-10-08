package api

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	textv1 "github.com/sukhmai/language-tutor/internal/gen/text/v1"
)

// The payload shape is what db.SnapshotWelcomeText writes: table rows via
// to_jsonb, so bytea is a "\x…" hex string and timestamps carry "+00:00".
const welcomePayloadFixture = `{
 "text": {"content": "Hola mundo.", "language": "es", "target_language": "en", "source": "youtube",
   "url": "https://www.youtube.com/watch?v=abc", "analyzed_at": "2026-10-05T20:51:30.638123+00:00",
   "translated_at": "2026-10-05T20:52:00+00:00", "transcript_source": "assemblyai",
   "audio_downloaded_at": "2026-10-05T20:50:00+00:00", "transcribed_at": "2026-10-05T20:50:30+00:00",
   "transcript_formatted_at": "2026-10-05T20:51:00+00:00", "audio_aligned_at": "2026-10-05T20:52:30+00:00"},
 "tokens": [
  {"position": 0, "surface": "Hola", "lemma": "hola", "pos": "INTJ", "tense": "", "mood": "", "person": "", "number": "",
   "frequency": 12.5, "frequency_rank": 3, "translation": "hello", "alt_translations": ["hi"],
   "lexeme_id": "11111111-1111-1111-1111-111111111111", "lexeme_sense_id": null, "start_offset": 0, "end_offset": 4},
  {"position": 1, "surface": "mundo", "lemma": "mundo", "pos": "NOUN", "tense": "", "mood": "", "person": "", "number": "Sing",
   "frequency": 9, "frequency_rank": 40, "translation": "world", "alt_translations": [],
   "lexeme_id": "22222222-2222-2222-2222-222222222222", "lexeme_sense_id": "33333333-3333-3333-3333-333333333333", "start_offset": 5, "end_offset": 10}
 ],
 "sentences": [{"position": 0, "source_start_offset": 0, "source_end_offset": 11, "token_start": 0, "token_end": 1, "source_text": "Hola mundo.", "translation": "Hello world."}],
 "track": {"waveform_peaks": "\\x0a141e28323c46505a64", "waveform_peak_hz": 10},
 "timings": [{"position": 0, "start_millis": 100, "end_millis": 400}, {"position": 1, "start_millis": 450, "end_millis": 900}],
 "excerpts": [
  {"token_start": 0, "token_end": 1, "start_millis": 100, "end_millis": 900, "has_audio": true, "text": "Hola mundo.", "translation": "Hello world.", "score": 7},
  {"token_start": 1, "token_end": 1, "start_millis": null, "end_millis": null, "has_audio": false, "text": "mundo", "translation": "world", "score": 2}
 ]
}`

func decodeFixture(t *testing.T) *welcomeLesson {
	t.Helper()
	id := uuid.New()
	row := &db.WelcomeLesson{ID: pgtype.UUID{Bytes: id, Valid: true}, Version: "welcome-es-en-vtest", Payload: []byte(welcomePayloadFixture)}
	lesson, err := (&WelcomeHandler{}).decode(row)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return lesson
}

func TestWelcomeLessonText(t *testing.T) {
	lesson := decodeFixture(t)
	text := lesson.text()

	if text.Id != lesson.row.ID.String() {
		t.Errorf("text id = %q, want the lesson id %q", text.Id, lesson.row.ID.String())
	}
	if text.Language != "es" || text.TargetLanguage != "en" || text.Source != "youtube" {
		t.Errorf("language/target/source = %q/%q/%q", text.Language, text.TargetLanguage, text.Source)
	}
	if text.AnalyzedAt != "2026-10-05T20:51:30Z" && text.AnalyzedAt != "2026-10-05T20:51:30.638123Z" {
		t.Errorf("analyzed_at = %q", text.AnalyzedAt)
	}
	if len(text.Tokens) != 2 || len(text.SentenceTranslations) != 1 {
		t.Fatalf("tokens=%d sentences=%d", len(text.Tokens), len(text.SentenceTranslations))
	}
	hola, mundo := text.Tokens[0], text.Tokens[1]
	if hola.LexemeId != "11111111-1111-1111-1111-111111111111" || hola.LexemeSenseId != "" {
		t.Errorf("hola ids = %q / %q (a null sense must stay empty)", hola.LexemeId, hola.LexemeSenseId)
	}
	if mundo.LexemeSenseId != "33333333-3333-3333-3333-333333333333" || mundo.Translation != "world" {
		t.Errorf("mundo = %+v", mundo)
	}
	if hola.Start != 0 || hola.End != 4 || mundo.Start != 5 || mundo.End != 10 {
		t.Errorf("offsets = %d-%d, %d-%d", hola.Start, hola.End, mundo.Start, mundo.End)
	}
	// A finished lesson must render with its whole checklist done, or the
	// reader would poll /submit/text/<id> and create a user for it.
	for _, step := range text.ProcessingSteps {
		if step.Status != textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_COMPLETE {
			t.Errorf("step %q = %v, want complete", step.Key, step.Status)
		}
	}
}

func TestWelcomeLessonWaveformAndTimings(t *testing.T) {
	lesson := decodeFixture(t)
	if lesson.peakHz != 10 || len(lesson.peaks) != 10 || lesson.peaks[0] != 0x0a || lesson.peaks[9] != 0x64 {
		t.Fatalf("peaks = %v hz %d (the \\x hex form must decode)", lesson.peaks, lesson.peakHz)
	}
	// 200ms..500ms at 10 buckets/s is buckets 2..5 (hi is inclusive of +1).
	window, hz := waveformWindow(lesson.peaks, lesson.peakHz, 200, 500)
	if hz != 10 || len(window) != 4 || window[0] != 0x1e {
		t.Errorf("window = %v hz %d", window, hz)
	}
	if got, hz := waveformWindow(nil, 0, 0, 1000); got != nil || hz != 0 {
		t.Errorf("no envelope should give nothing, got %v %d", got, hz)
	}
	// A window running past the end clamps rather than panicking.
	if got, _ := waveformWindow(lesson.peaks, lesson.peakHz, 800, 60000); len(got) != 2 {
		t.Errorf("clamped window = %v", got)
	}
}

func TestWelcomeLessonExcerpts(t *testing.T) {
	out := decodeFixture(t).excerpts()
	if len(out.Suggestions) != 2 {
		t.Fatalf("suggestions = %d", len(out.Suggestions))
	}
	audio, textOnly := out.Suggestions[0], out.Suggestions[1]
	if !audio.HasAudio || audio.StartMillis != 100 || audio.EndMillis != 900 || audio.Score != 7 {
		t.Errorf("audio excerpt = %+v", audio)
	}
	if textOnly.HasAudio || textOnly.StartMillis != 0 || textOnly.EndMillis != 0 {
		t.Errorf("text-only excerpt must carry no times, got %+v", textOnly)
	}
}
