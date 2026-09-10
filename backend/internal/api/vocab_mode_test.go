package api

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
	"github.com/sukhmai/language-tutor/internal/review"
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
			name:       "persisted typed recognition",
			storedMode: "typed_recognition",
			want:       vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION,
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

func TestNextReviewModeForCardParsesTypedRecognition(t *testing.T) {
	card := &db.ReviewCard{NextReviewMode: "typed_recognition"}
	if got := nextReviewModeForCard(card); got != vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION {
		t.Fatalf("nextReviewModeForCard() = %v, want typed recognition", got)
	}
}

func TestReviewModeProbabilitiesAtMasteryBoundaries(t *testing.T) {
	tests := []struct {
		name                                   string
		mastery                                float64
		wantRecognition, wantTyped, wantRecall float64
	}{
		{name: "no mastery", mastery: 0, wantRecognition: 0.5, wantTyped: 0.3, wantRecall: 0.2},
		{name: "full mastery", mastery: 1, wantRecognition: 0.1, wantTyped: 0.3, wantRecall: 0.6},
		{name: "clamped above one", mastery: 2, wantRecognition: 0.1, wantTyped: 0.3, wantRecall: 0.6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recognition, typed, recall := reviewModeProbabilities(tt.mastery)
			if recognition != tt.wantRecognition || typed != tt.wantTyped || recall != tt.wantRecall {
				t.Fatalf("reviewModeProbabilities(%v) = (%v, %v, %v), want (%v, %v, %v)",
					tt.mastery, recognition, typed, recall,
					tt.wantRecognition, tt.wantTyped, tt.wantRecall)
			}
		})
	}
}

func TestChooseNextReviewModeWithoutContextNeverSchedulesRecall(t *testing.T) {
	for _, mastery := range []float64{0, 0.5, 1} {
		for i := 0; i < 100; i++ {
			mode := chooseNextReviewMode(mastery, false)
			if mode == "recall" {
				t.Fatalf("chooseNextReviewMode(%v, false) scheduled recall", mastery)
			}
		}
	}
}

func TestPassageTitleFallsBackToContentPreview(t *testing.T) {
	long := "La casa de mis abuelos olía a sal y a madera vieja, y nadie nos esperaba nunca con prisa."

	tests := []struct {
		name    string
		row     *db.GetPassageSourcesByIDsRow
		want    string
		wantLen int
	}{
		{
			name: "thread title wins",
			row:  &db.GetPassageSourcesByIDsRow{Title: "Un verano en Cádiz", Content: long},
			want: "Un verano en Cádiz",
		},
		{
			name: "blank title falls back to content",
			row:  &db.GetPassageSourcesByIDsRow{Title: "   ", Content: "Una frase corta."},
			want: "Una frase corta.",
		},
		{
			name: "whitespace in the preview is collapsed",
			row:  &db.GetPassageSourcesByIDsRow{Content: "Una   frase\n\ncorta."},
			want: "Una frase corta.",
		},
		{
			name:    "long content is truncated with an ellipsis",
			row:     &db.GetPassageSourcesByIDsRow{Content: long},
			wantLen: passageTitlePreviewRunes + 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := passageTitle(tt.row)
			if tt.want != "" && got != tt.want {
				t.Fatalf("passageTitle() = %q, want %q", got, tt.want)
			}
			if tt.wantLen != 0 {
				if n := len([]rune(got)); n != tt.wantLen {
					t.Fatalf("passageTitle() length = %d, want %d", n, tt.wantLen)
				}
				if !strings.HasSuffix(got, "…") {
					t.Fatalf("passageTitle() = %q, want a trailing ellipsis", got)
				}
			}
		})
	}
}

func TestPromptTranslationUsesTheSavedSenseNotARandomContext(t *testing.T) {
	id := pgtype.UUID{Valid: true}
	h := &VocabHandler{}
	translations, err := h.resolvePromptTranslations(context.Background(), "es", []*db.UserWord{{
		ID: id, Lemma: "correr", Pos: "VERB", Translation: "to flow",
	}}, map[pgtype.UUID]*db.WordContext{
		id: {Pos: "VERB", Translation: "to run, to jog"},
	})
	if err != nil {
		t.Fatalf("resolvePromptTranslations() error = %v", err)
	}
	if got := translations[id]; got != "to flow" {
		t.Fatalf("prompt translation = %q, want saved sense translation %q", got, "to flow")
	}
}

func TestCompareDictionaryAlternative(t *testing.T) {
	candidates := []*db.GetCanonicalDictionarySensesForLemmaRow{
		{Lemma: "gracioso", Translation: "funny, amusing"},
	}

	if result, matched := compareDictionaryAlternative("gracioso", "entertaining, amusing, funny", candidates); !matched || result != review.Exact {
		t.Fatalf("gracioso result = (%v, %v), want (Exact, true)", result, matched)
	}
	if result, matched := compareDictionaryAlternative("Gracioso", "entertaining, amusing, funny", candidates); !matched || result != review.Close {
		t.Fatalf("Gracioso result = (%v, %v), want (Close, true)", result, matched)
	}
	if result, matched := compareDictionaryAlternative("gracioso", "graceful, pleasing", candidates); matched || result != review.Incorrect {
		t.Fatalf("unrelated sense result = (%v, %v), want (Incorrect, false)", result, matched)
	}
}
