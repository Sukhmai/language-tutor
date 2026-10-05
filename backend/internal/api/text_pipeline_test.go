package api

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	textv1 "github.com/sukhmai/language-tutor/internal/gen/text/v1"
)

func TestProcessingStepsForYouTubeText(t *testing.T) {
	downloadedAt := pgtype.Timestamptz{Time: time.Date(2026, 8, 19, 12, 0, 0, 0, time.UTC), Valid: true}
	row := &db.Text{
		Source:                 "youtube",
		TranscriptSource:       pgtype.Text{String: "youtube_caption", Valid: true},
		TranscriptDownloadedAt: downloadedAt,
	}

	steps := processingSteps(row, false)
	if got, want := len(steps), 5; got != want {
		t.Fatalf("processingSteps() returned %d steps, want %d", got, want)
	}
	if got, want := steps[0].Status, textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_COMPLETE; got != want {
		t.Errorf("download status = %v, want %v", got, want)
	}
	if got, want := steps[1].Status, textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_IN_PROGRESS; got != want {
		t.Errorf("format status = %v, want %v", got, want)
	}
	if got, want := steps[2].Status, textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_PENDING; got != want {
		t.Errorf("analyze status = %v, want %v", got, want)
	}
}

func TestProcessingStepsForAudioTranscript(t *testing.T) {
	completed := pgtype.Timestamptz{Time: time.Date(2026, 8, 19, 12, 0, 0, 0, time.UTC), Valid: true}
	row := &db.Text{Source: "youtube", TranscriptSource: pgtype.Text{String: "audio_stt", Valid: true}, AudioDownloadedAt: completed, TranscribedAt: completed}
	steps := processingSteps(row, false)
	if got, want := len(steps), 7; got != want {
		t.Fatalf("processingSteps() returned %d steps, want %d", got, want)
	}
	if steps[0].Key != "download_audio" || steps[0].Status != textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_COMPLETE {
		t.Errorf("audio download step = %#v", steps[0])
	}
	if steps[1].Key != "transcribe" || steps[1].Status != textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_COMPLETE {
		t.Errorf("transcribe step = %#v", steps[1])
	}
	if steps[2].Key != "format" || steps[2].Status != textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_IN_PROGRESS {
		t.Errorf("format step = %#v", steps[2])
	}
}

func TestProcessingStepsForPastedText(t *testing.T) {
	steps := processingSteps(&db.Text{Source: "text"}, false)
	if got, want := len(steps), 4; got != want {
		t.Fatalf("processingSteps() returned %d steps, want %d", got, want)
	}
	if got := steps[len(steps)-1].Key; got != "translate" {
		t.Errorf("last step = %q, want translate (no excerpts for pasted text)", got)
	}
}

func TestProcessingStepsAlignRunsAlongsideTranslate(t *testing.T) {
	done := pgtype.Timestamptz{Time: time.Date(2026, 8, 19, 12, 0, 0, 0, time.UTC), Valid: true}
	later := pgtype.Timestamptz{Time: done.Time.Add(time.Minute), Valid: true}
	base := db.Text{
		Source: "youtube", TranscriptSource: pgtype.Text{String: "audio_stt", Valid: true},
		AudioDownloadedAt: done, TranscribedAt: done, TranscriptFormattedAt: done, AnalyzedAt: done,
	}
	const (
		pending    = textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_PENDING
		inProgress = textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_IN_PROGRESS
		complete   = textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_COMPLETE
	)

	running := base
	steps := processingSteps(&running, false)
	if steps[4].Status != inProgress || steps[5].Status != inProgress || steps[6].Status != pending {
		t.Errorf("both running: translate=%v align=%v excerpts=%v", steps[4].Status, steps[5].Status, steps[6].Status)
	}

	alignedOnly := base
	alignedOnly.AudioAlignedAt = done
	steps = processingSteps(&alignedOnly, false)
	if steps[5].Status != complete || steps[6].Status != pending {
		t.Errorf("aligned, translating: align=%v excerpts=%v", steps[5].Status, steps[6].Status)
	}

	both := base
	both.AudioAlignedAt = done
	both.TranslatedAt = later
	steps = processingSteps(&both, false)
	if steps[6].Key != "excerpts" || steps[6].Status != inProgress {
		t.Errorf("translated and aligned, plan not yet written: excerpts = %#v, want in progress", steps[6])
	}

	planned := both
	planned.ExcerptsPlannedAt = pgtype.Timestamptz{Time: later.Time.Add(time.Second), Valid: true}
	steps = processingSteps(&planned, false)
	if steps[6].Status != complete || steps[6].CompletedAt != planned.ExcerptsPlannedAt.Time.Format(time.RFC3339) {
		t.Errorf("excerpts step = %#v, want complete at excerpts_planned_at", steps[6])
	}

	legacy := base
	legacy.TranslatedAt = done
	steps = processingSteps(&legacy, true)
	if steps[5].Status != complete || steps[6].Status != inProgress {
		t.Errorf("legacy aligned row, unplanned: align=%v excerpts=%v, want complete / in progress", steps[5].Status, steps[6].Status)
	}
}
