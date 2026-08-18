package mastery

import (
	"math"
	"testing"
)

func TestScoreUsesProbePriorUntilDirectEvidenceArrives(t *testing.T) {
	state := State{ProvisionalProbability: 0.8, ProvisionalStrength: 4}
	if got := Score(state); got != 0.8 {
		t.Fatalf("Score(prior) = %v, want 0.8", got)
	}

	state = ApplyEvidence(state, 0, 1)
	if got := Score(state); got >= 0.8 || got <= 0.5 {
		t.Fatalf("Score(after failure) = %v, want between 0.5 and 0.8", got)
	}
}

func TestScoreDoesNotTreatProbeAsThousandsOfReviews(t *testing.T) {
	state := State{ProvisionalProbability: 0.99, ProvisionalStrength: 4}
	state = ApplyEvidence(state, 0, 1.5)
	if got := Score(state); got >= 0.99 {
		t.Fatalf("Score(after production failure) = %v, expected to move below prior", got)
	}
}

func TestScoreUsesConservativeFallbackForUnverifiedWord(t *testing.T) {
	state := ApplyEvidence(State{}, 0, EvidenceWeight(SkillMeaningRecognition, "scheduled_review"))
	if got := Score(state); math.Abs(got-0.2) > 1e-9 {
		t.Fatalf("Score(after wrong recognition) = %v, want 0.2", got)
	}

	state = ApplyEvidence(State{}, 1, EvidenceWeight(SkillMeaningRecognition, "scheduled_review"))
	if got := Score(state); math.Abs(got-0.4) > 1e-9 {
		t.Fatalf("Score(after correct recognition) = %v, want 0.4", got)
	}
}

func TestVerifiedScoreDistinguishesNoEvidence(t *testing.T) {
	state := State{ProvisionalProbability: 0.9, ProvisionalStrength: 4}
	if _, ok := VerifiedScore(state); ok {
		t.Fatal("VerifiedScore should be undefined without direct evidence")
	}
	state = ApplyEvidence(state, 1, 1)
	if score, ok := VerifiedScore(state); !ok || score <= 0.5 {
		t.Fatalf("VerifiedScore = (%v, %v), want a defined positive estimate", score, ok)
	}
}

func TestEvidenceWeightKeepsProductionStrongerThanRecognition(t *testing.T) {
	if EvidenceWeight(SkillProduction, "scheduled_review") <= EvidenceWeight(SkillMeaningRecognition, "scheduled_review") {
		t.Fatal("production should carry more evidence weight than recognition")
	}
}

func TestCompositeScoreIgnoresEmptySkillRows(t *testing.T) {
	states := []State{
		{},
		{ProvisionalProbability: 0.8, ProvisionalStrength: 4},
		{ProvisionalProbability: 0.4, ProvisionalStrength: 4},
	}
	if got := CompositeScore(states); math.Abs(got-0.6) > 1e-9 {
		t.Fatalf("CompositeScore = %v, want 0.6", got)
	}
}
