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

	steps := processingSteps(row)
	if got, want := len(steps), 4; got != want {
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

func TestProcessingStepsSkipTranscriptStagesForNormalText(t *testing.T) {
	row := &db.Text{Source: "paste"}
	steps := processingSteps(row)

	for _, step := range steps[:2] {
		if step.Status != textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_SKIPPED {
			t.Errorf("step %q status = %v, want skipped", step.Key, step.Status)
		}
	}
	if got, want := steps[2].Status, textv1.ProcessingStepStatus_PROCESSING_STEP_STATUS_IN_PROGRESS; got != want {
		t.Errorf("analyze status = %v, want %v", got, want)
	}
}

func TestProcessingStepsForAudioTranscript(t *testing.T) {
	completed := pgtype.Timestamptz{Time: time.Date(2026, 8, 19, 12, 0, 0, 0, time.UTC), Valid: true}
	row := &db.Text{Source: "youtube", TranscriptSource: pgtype.Text{String: "audio_stt", Valid: true}, AudioDownloadedAt: completed, TranscribedAt: completed}
	steps := processingSteps(row)
	if got, want := len(steps), 5; got != want {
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
