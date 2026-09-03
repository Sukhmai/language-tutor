package text

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
	"github.com/sukhmai/language-tutor/internal/jobs"
)

// prosodyWindowPadMillis is the lead-in / lead-out added when cutting the
// native clip, so a word's onset and release are not clipped by the token
// boundaries (mirrors the smaller pad GetAudioPlayback uses for playback).
const prosodyWindowPadMillis = 150

// HandleScoreShadowProsody fills in the rhythm-and-intonation half of a
// pronunciation attempt after AssessShadowing has already returned the
// segmental scores. It compares the learner's recording against this text's
// own native audio for the same words. Safe to retry: the attempt row carries
// its own "pending" flag and the write is a single UPDATE.
func (h *Handlers) HandleScoreShadowProsody(ctx context.Context, t *asynq.Task) error {
	var payload jobs.ShadowProsodyPayload
	if err := json.Unmarshal(t.Payload(), &payload); err != nil {
		return fmt.Errorf("unmarshal shadow prosody payload: %w", err)
	}
	var attemptID pgtype.UUID
	if err := attemptID.Scan(payload.AttemptID); err != nil {
		return fmt.Errorf("parse attempt id %q: %w", payload.AttemptID, err)
	}

	attempt, err := h.queries.GetPronunciationAttemptByID(ctx, attemptID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // the attempt (or its text) was deleted before we ran
		}
		return fmt.Errorf("get pronunciation attempt: %w", err)
	}
	if attempt.ProsodyStatus != "pending" {
		return nil // already scored on an earlier attempt of this job
	}
	if h.media == nil || !attempt.AudioStorageKey.Valid {
		return h.finishProsody(ctx, attemptID, prosodyScores{status: "unavailable"})
	}

	native, err := h.queries.GetTextTokenAudioTimingsInRange(ctx, db.GetTextTokenAudioTimingsInRangeParams{
		TextID:     attempt.TextID,
		Position:   attempt.TokenStart,
		Position_2: attempt.TokenEnd,
	})
	if err != nil {
		return fmt.Errorf("get native token timings: %w", err)
	}
	if len(native) == 0 {
		// Caption-only or pasted text: no native audio to compare against.
		return h.finishProsody(ctx, attemptID, prosodyScores{status: "unavailable"})
	}

	learnerWords, err := parseAzureWordTimings(attempt.ProviderRaw)
	if err != nil {
		slog.Warn("shadow prosody: could not read learner word timings", "attempt_id", payload.AttemptID, "err", err)
	}

	scores := prosodyScores{status: "complete"}
	scores.pace, scores.rhythm = scoreRhythm(native, learnerWords)

	if inton, err := h.scoreIntonation(ctx, attempt, native, learnerWords); err != nil {
		slog.Warn("shadow prosody: intonation scoring skipped", "attempt_id", payload.AttemptID, "err", err)
	} else {
		scores.intonation = inton.score
		scores.nativePitch = inton.nativePitch
		scores.learnerPitch = inton.learnerPitch
	}

	return h.finishProsody(ctx, attemptID, scores)
}

type prosodyScores struct {
	status                   string
	pace, rhythm, intonation float64
	// The two resampled pitch contours behind the intonation score, persisted
	// as prosody_detail for the feedback panel's overlay. Empty when the pitch
	// could not be read.
	nativePitch, learnerPitch []float64
}

// ProsodyDetail is the JSON shape stored in
// pronunciation_attempts.prosody_detail: the bulky per-attempt arrays that back
// the feedback panel's pitch overlay but don't warrant their own columns. The
// API layer unmarshals the same shape when serving GetShadowingAttempt.
type ProsodyDetail struct {
	NativePitch  []float64 `json:"native_pitch"`
	LearnerPitch []float64 `json:"learner_pitch"`
}

// finishProsody writes the scoring outcome. It no longer deletes the learner
// recording: the feedback panel plays it back, so the R2 "shadow/" lifecycle
// rule (docs/audio-r2.md) plus a best-effort delete from the client on close
// are now the cleanup path.
func (h *Handlers) finishProsody(ctx context.Context, attemptID pgtype.UUID, s prosodyScores) error {
	params := db.SetPronunciationAttemptProsodyParams{ID: attemptID, ProsodyStatus: s.status}
	if s.status == "complete" {
		params.PaceRatio = pgtype.Float8{Float64: s.pace, Valid: true}
		params.RhythmScore = pgtype.Float8{Float64: s.rhythm, Valid: true}
		params.IntonationScore = pgtype.Float8{Float64: s.intonation, Valid: true}
		if len(s.nativePitch) > 0 && len(s.learnerPitch) > 0 {
			detail, err := json.Marshal(ProsodyDetail{NativePitch: s.nativePitch, LearnerPitch: s.learnerPitch})
			if err != nil {
				return fmt.Errorf("marshal prosody detail: %w", err)
			}
			params.ProsodyDetail = detail
		}
	}
	if err := h.queries.SetPronunciationAttemptProsody(ctx, params); err != nil {
		return fmt.Errorf("save prosody scores: %w", err)
	}
	return nil
}

// --- pure scoring (no I/O; unit-tested directly) ---

// wordTiming is one spoken word's position in a recording, in milliseconds.
type wordTiming struct {
	surface   string
	startMs   int
	durMs     int
	errorType string // normalized: "none" | "mispronunciation" | "omission" | "insertion"
}

// scoreRhythm compares the per-word duration profile of the learner's delivery
// against the native speaker's for the same words.
//
//   - pace   = total learner speech time / total native speech time. 1.0 is
//     matched; <1 is faster than native, >1 is slower.
//   - rhythm = 0..100 from the correlation of the two normalized duration
//     profiles: does the learner lengthen and shorten the same words the native
//     speaker does. With too few comparable words to correlate, it falls back
//     to how close pace is to 1.0.
//
// Learner words flagged as insertions are dropped; omissions contribute a
// zero-length slot so the profiles stay word-aligned to the native list.
func scoreRhythm(native []*db.GetTextTokenAudioTimingsInRangeRow, learner []wordTiming) (pace, rhythm float64) {
	nd := make([]float64, len(native))
	var nativeTotal float64
	for i, n := range native {
		d := float64(n.EndMillis - n.StartMillis)
		if d < 0 {
			d = 0
		}
		nd[i] = d
		nativeTotal += d
	}

	spoken := make([]wordTiming, 0, len(learner))
	for _, w := range learner {
		if w.errorType == "insertion" {
			continue
		}
		spoken = append(spoken, w)
	}
	ld := make([]float64, len(native))
	var learnerTotal float64
	for i := range native {
		if i < len(spoken) {
			d := float64(spoken[i].durMs)
			if d < 0 {
				d = 0
			}
			ld[i] = d
			learnerTotal += d
		}
	}

	if nativeTotal > 0 {
		pace = learnerTotal / nativeTotal
	}

	// Correlate only over words both speakers actually voiced.
	var nx, lx []float64
	for i := range native {
		if nd[i] > 0 && ld[i] > 0 {
			nx = append(nx, nd[i])
			lx = append(lx, ld[i])
		}
	}
	if len(nx) >= 3 {
		r := pearson(normalizeSum(nx), normalizeSum(lx))
		rhythm = clamp01(math.Max(0, r)) * 100
		return pace, rhythm
	}
	// Not enough words to read a profile: reward a near-native tempo.
	rhythm = clamp01(1-math.Abs(1-pace)) * 100
	return pace, rhythm
}

func normalizeSum(v []float64) []float64 {
	var total float64
	for _, x := range v {
		total += x
	}
	if total == 0 {
		return v
	}
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = x / total
	}
	return out
}

func pearson(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var ma, mb float64
	for i := range a {
		ma += a[i]
		mb += b[i]
	}
	ma /= float64(len(a))
	mb /= float64(len(b))
	var num, da, dbb float64
	for i := range a {
		x, y := a[i]-ma, b[i]-mb
		num += x * y
		da += x * x
		dbb += y * y
	}
	if da == 0 || dbb == 0 {
		return 0
	}
	return num / math.Sqrt(da*dbb)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// parseAzureWordTimings pulls the learner's per-word millisecond spans out of
// the persisted Azure payload, reusing the same response types the live scorer
// parses.
func parseAzureWordTimings(raw []byte) ([]wordTiming, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var parsed azureDetailedResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode stored Azure payload: %w", err)
	}
	if len(parsed.NBest) == 0 {
		return nil, nil
	}
	words := make([]wordTiming, 0, len(parsed.NBest[0].Words))
	for _, w := range parsed.NBest[0].Words {
		words = append(words, wordTiming{
			surface:   w.Word,
			startMs:   hundredNanosToMillis(w.Offset),
			durMs:     hundredNanosToMillis(w.Duration),
			errorType: normalizeErrorType(w.assessment().ErrorType),
		})
	}
	return words, nil
}

// --- intonation (I/O + analyzer call; best-effort) ---

// intonationResult carries the analyzer's pitch-contour match plus the two
// resampled contours it was computed from (for the client's overlay).
type intonationResult struct {
	score                     float64
	nativePitch, learnerPitch []float64
}

// scoreIntonation cuts the native clip for this phrase, hands both clips and
// their word spans to the Python analyzer, and returns its 0..100 pitch-contour
// match plus the resampled contours. Any failure here is non-fatal to the job.
func (h *Handlers) scoreIntonation(
	ctx context.Context,
	attempt *db.PronunciationAttempt,
	native []*db.GetTextTokenAudioTimingsInRangeRow,
	learner []wordTiming,
) (intonationResult, error) {
	if h.analyzer == nil {
		return intonationResult{}, errors.New("analyzer not configured")
	}
	learnerWav, err := h.media.GetBytes(ctx, attempt.AudioStorageKey.String)
	if err != nil {
		return intonationResult{}, fmt.Errorf("read learner recording: %w", err)
	}

	track, err := h.queries.GetTextAudioTrack(ctx, attempt.TextID)
	if err != nil {
		return intonationResult{}, fmt.Errorf("get native audio track: %w", err)
	}
	trackBytes, err := h.media.GetBytes(ctx, track.StorageKey)
	if err != nil {
		return intonationResult{}, fmt.Errorf("read native track: %w", err)
	}

	windowStart := int(native[0].StartMillis) - prosodyWindowPadMillis
	if windowStart < 0 {
		windowStart = 0
	}
	windowEnd := int(native[len(native)-1].EndMillis) + prosodyWindowPadMillis

	nativeClip, err := sliceToWav16k(ctx, trackBytes, windowStart, windowEnd)
	if err != nil {
		return intonationResult{}, fmt.Errorf("cut native clip: %w", err)
	}

	nativeSpans := make([]*analyzerv1.WordSpan, len(native))
	for i, n := range native {
		nativeSpans[i] = &analyzerv1.WordSpan{
			Surface:     n.Surface,
			StartMillis: clampNonNeg(int(n.StartMillis) - windowStart),
			EndMillis:   clampNonNeg(int(n.EndMillis) - windowStart),
		}
	}
	learnerSpans := make([]*analyzerv1.WordSpan, 0, len(learner))
	for _, w := range learner {
		if w.errorType == "insertion" || w.errorType == "omission" {
			continue
		}
		learnerSpans = append(learnerSpans, &analyzerv1.WordSpan{
			Surface:     w.surface,
			StartMillis: clampNonNeg(w.startMs),
			EndMillis:   clampNonNeg(w.startMs + w.durMs),
		})
	}

	resp, err := h.analyzer.ScoreProsody(ctx, &analyzerv1.ScoreProsodyRequest{
		NativeAudio:  nativeClip,
		LearnerAudio: learnerWav,
		NativeWords:  nativeSpans,
		LearnerWords: learnerSpans,
	})
	if err != nil {
		return intonationResult{}, err
	}
	return intonationResult{
		score:        resp.IntonationScore,
		nativePitch:  resp.NativeContour,
		learnerPitch: resp.LearnerContour,
	}, nil
}

func clampNonNeg(v int) int32 {
	if v < 0 {
		return 0
	}
	return int32(v)
}

// sliceToWav16k decodes an arbitrary compressed audio blob and returns the
// [startMs, endMs] window as 16 kHz mono PCM WAV. ffmpeg is a shell-out for the
// same reason internal/text/waveform.go's is: no pure-Go decoder covers the
// Opus-in-WebM / AAC-in-M4A streams yt-dlp stores.
func sliceToWav16k(ctx context.Context, src []byte, startMs, endMs int) ([]byte, error) {
	if endMs <= startMs {
		return nil, fmt.Errorf("empty audio window [%d, %d]", startMs, endMs)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	tmp, err := os.CreateTemp("", "shadow-native-*")
	if err != nil {
		return nil, fmt.Errorf("temp file: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(src); err != nil {
		tmp.Close()
		return nil, fmt.Errorf("write temp: %w", err)
	}
	tmp.Close()

	// -ss before -i is a fast input seek; -t is an output duration, which
	// avoids the -ss/-to reference-frame ambiguity across ffmpeg versions.
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-nostdin",
		"-ss", msToSeconds(startMs),
		"-t", msToSeconds(endMs-startMs),
		"-i", tmp.Name(),
		"-ac", "1",
		"-ar", "16000",
		"-f", "wav",
		"-",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if len(out) < 44 { // WAV header size
		return nil, fmt.Errorf("ffmpeg produced no audio")
	}
	return out, nil
}

func msToSeconds(ms int) string {
	return strconv.FormatFloat(float64(ms)/1000, 'f', 3, 64)
}
