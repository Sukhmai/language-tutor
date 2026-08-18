package api

import (
	"testing"

	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
)

func TestNextReviewModeForWord(t *testing.T) {
	tests := []struct {
		name       string
		storedMode string
		want       vocabv1.ReviewMode
	}{
		{
			name:       "persisted recognition",
			storedMode: "recognition",
			want:       vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION,
		},
		{
			name:       "persisted recall",
			storedMode: "recall",
			want:       vocabv1.ReviewMode_REVIEW_MODE_RECALL,
		},
		{
			name:       "unknown stored value is safe",
			storedMode: "",
			want:       vocabv1.ReviewMode_REVIEW_MODE_RECALL,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := &db.UserWord{NextReviewMode: tt.storedMode}
			if got := nextReviewModeForWord(row); got != tt.want {
				t.Fatalf("nextReviewModeForWord() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRecognitionChanceStartsAtHalfAndFavorsRecallWithMastery(t *testing.T) {
	if got := recognitionChance(0); got != 0.5 {
		t.Fatalf("recognitionChance(0) = %v, want 0.5", got)
	}
	if got := recognitionChance(1); got != minRecognitionMastery {
		t.Fatalf("recognitionChance(1) = %v, want %v", got, minRecognitionMastery)
	}
}
