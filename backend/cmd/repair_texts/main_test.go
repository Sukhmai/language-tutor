package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/jobs"
)

func stamp(at time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: at, Valid: true}
}

func TestNextStages(t *testing.T) {
	now := time.Date(2026, 10, 12, 20, 0, 0, 0, time.UTC)
	old := now.Add(-2 * time.Hour)
	recent := now.Add(-5 * time.Minute)
	base := textState{source: "youtube", transcriptSource: "audio_stt", hasContent: true,
		createdAt: old, analyzedAt: stamp(old), translatedAt: stamp(old),
		alignedAt: stamp(old), hasSentences: true}
	cases := []struct {
		name  string
		state textState
		want  []string
	}{
		{"fetch", textState{source: "youtube", createdAt: old}, []string{jobs.TypeFetchTranscript}},
		{"format", textState{source: "youtube", hasContent: true, createdAt: old}, []string{jobs.TypeFormatTranscript}},
		{"analyze", textState{source: "youtube", hasContent: true, createdAt: old, formattedAt: stamp(old)}, []string{jobs.TypeAnalyzeText}},
		{"paste analyze", textState{source: "paste", hasContent: true, createdAt: old}, []string{jobs.TypeAnalyzeText}},
		{"translate and align", func() textState {
			s := base
			s.translatedAt = pgtype.Timestamptz{}
			s.alignedAt = pgtype.Timestamptz{}
			s.hasSentences = false
			return s
		}(), []string{jobs.TypeTranslateText, jobs.TypeAlignTextAudio}},
		{"legacy missing sentences", func() textState { s := base; s.hasSentences = false; return s }(), []string{jobs.TypeTranslateText}},
		{"plan", base, []string{jobs.TypePlanExcerpts}},
		{"caption plan without alignment", func() textState {
			s := base
			s.transcriptSource = "youtube_caption"
			s.alignedAt = pgtype.Timestamptz{}
			return s
		}(), []string{jobs.TypePlanExcerpts}},
		{"old timings count as aligned", func() textState { s := base; s.alignedAt = pgtype.Timestamptz{}; s.hasTimings = true; return s }(), []string{jobs.TypePlanExcerpts}},
		{"completed", func() textState { s := base; s.excerptsPlannedAt = stamp(old); return s }(), nil},
		{"completed empty plan is preserved", func() textState { s := base; s.excerptsPlannedAt = stamp(old); s.hasSentences = false; return s }(), nil},
		{"completed plan is not realigned", func() textState {
			s := base
			s.excerptsPlannedAt = stamp(old)
			s.alignedAt = pgtype.Timestamptz{}
			return s
		}(), nil},
		{"recent translation waits", func() textState {
			s := base
			s.translatedAt = pgtype.Timestamptz{}
			s.analyzedAt = stamp(recent)
			return s
		}(), nil},
		{"recent plan waits", func() textState { s := base; s.translatedAt = stamp(recent); return s }(), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := nextStages(tc.state, now, 30*time.Minute)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("stages = %v, want %v", got, tc.want)
			}
		})
	}
}
