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
	state = ApplyEvidence(state, 0, 1)
	if got := Score(state); got >= 0.99 {
		t.Fatalf("Score(after failure) = %v, expected to move below prior", got)
	}
}

func TestSkillScoreFallsBackToConservativeBaselineWithNoPrior(t *testing.T) {
	state := ApplyEvidence(State{}, 0, SourceWeight("scheduled_review"))
	if got := SkillScore(state, 0); math.Abs(got-0.225) > 1e-9 {
		t.Fatalf("SkillScore(after wrong, no prior) = %v, want 0.225", got)
	}

	state = ApplyEvidence(State{}, 1, SourceWeight("scheduled_review"))
	if got := SkillScore(state, 0); math.Abs(got-(1.63/2.8)) > 1e-9 {
		t.Fatalf("SkillScore(after correct, no prior) = %v, want %v", got, 1.63/2.8)
	}
}

func TestSkillScoreReachesOneForAFullCorrectEvidenceWindow(t *testing.T) {
	state := State{ProvisionalProbability: UnverifiedPriorProbability, ProvisionalStrength: UnverifiedPriorStrength}
	for range int(RecencyWindow) {
		state = ApplyEvidence(state, 1, 1)
	}
	if got := Score(state); got != 1 {
		t.Fatalf("Score(full correct window) = %v, want 1", got)
	}

	state = ApplyEvidence(state, 0, 1)
	if got := Score(state); got >= 1 {
		t.Fatalf("Score(after a recent miss) = %v, want below 1", got)
	}
}

func TestSkillScoreInheritsFallbackPriorWhenSkillHasNoPriorOfItsOwn(t *testing.T) {
	// A freshly introduced skill (no provisional prior) scored against the
	// word composite: with no evidence it reports exactly the composite.
	if got := SkillScore(State{}, 0.72); math.Abs(got-0.72) > 1e-9 {
		t.Fatalf("SkillScore(no evidence, fallback 0.72) = %v, want 0.72", got)
	}
	// One correct answer moves it up from the inherited level, one wrong
	// answer moves it down.
	up := SkillScore(ApplyEvidence(State{}, 1, 1), 0.72)
	down := SkillScore(ApplyEvidence(State{}, 0, 1), 0.72)
	if !(up > 0.72 && down < 0.72) {
		t.Fatalf("expected down < 0.72 < up, got down=%v up=%v", down, up)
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

func TestDifficultyWeightKeepsProductionAboveRecall(t *testing.T) {
	if !(DifficultyWeight(SkillProduction) > DifficultyWeight(SkillCuedRecall) &&
		DifficultyWeight(SkillCuedRecall) > DifficultyWeight(SkillMeaningRecognition)) {
		t.Fatalf("want production > cued_recall > meaning_recognition, got %v %v %v",
			DifficultyWeight(SkillProduction), DifficultyWeight(SkillCuedRecall),
			DifficultyWeight(SkillMeaningRecognition))
	}
	if DifficultyWeight(SkillLegacyTypedRecognition) != DifficultyWeight(SkillCuedRecall) {
		t.Fatalf("legacy typed-recognition weight = %v, want cued-recall weight %v",
			DifficultyWeight(SkillLegacyTypedRecognition), DifficultyWeight(SkillCuedRecall))
	}
}

func TestSourceWeightDiscountsPassiveEncounters(t *testing.T) {
	if SourceWeight("passive_text") >= SourceWeight("scheduled_review") {
		t.Fatal("passive text should be weaker evidence than a scheduled answer")
	}
}

func TestCompositeIgnoresEmptySkillRowsAndWeightsByDifficulty(t *testing.T) {
	skills := []SkillState{
		{Skill: SkillProduction, State: State{}}, // empty: ignored
		{Skill: SkillMeaningRecognition, State: State{ProvisionalProbability: 0.8, ProvisionalStrength: 4}},
		{Skill: SkillCuedRecall, State: State{ProvisionalProbability: 0.4, ProvisionalStrength: 4}},
	}
	// (1.0*0.8 + 1.5*0.4) / (1.0 + 1.5) = 1.4 / 2.5
	if got := Composite(skills); math.Abs(got-0.56) > 1e-9 {
		t.Fatalf("Composite = %v, want 0.56", got)
	}
}

func TestCompositeUnchangedWhenNewSkillEntersAtInheritedPrior(t *testing.T) {
	existing := []SkillState{
		{Skill: SkillMeaningRecognition, State: State{ProvisionalProbability: 0.8, ProvisionalStrength: 4}},
		{Skill: SkillCuedRecall, State: State{ProvisionalProbability: 0.6, ProvisionalStrength: 4}},
	}
	base := Composite(existing)

	// Introduce production seeded at the composite, no evidence yet.
	introduced := append(append([]SkillState{}, existing...),
		SkillState{Skill: SkillProduction, State: State{ProvisionalProbability: base, ProvisionalStrength: NewSkillPriorStrength}})
	if got := Composite(introduced); math.Abs(got-base) > 1e-9 {
		t.Fatalf("introducing a skill moved composite: %v -> %v", base, got)
	}

	// A correct answer on the new skill raises the composite; a wrong one lowers it.
	correct := append(append([]SkillState{}, existing...),
		SkillState{Skill: SkillProduction, State: ApplyEvidence(State{ProvisionalProbability: base, ProvisionalStrength: NewSkillPriorStrength}, 1, 1)})
	wrong := append(append([]SkillState{}, existing...),
		SkillState{Skill: SkillProduction, State: ApplyEvidence(State{ProvisionalProbability: base, ProvisionalStrength: NewSkillPriorStrength}, 0, 1)})
	if !(Composite(correct) > base && Composite(wrong) < base) {
		t.Fatalf("want wrong < base < correct, got wrong=%v base=%v correct=%v",
			Composite(wrong), base, Composite(correct))
	}
}

func TestRecencyWindowKeepsLongAnsweredWordsMovable(t *testing.T) {
	s := State{ProvisionalProbability: 0.5, ProvisionalStrength: 2}
	for range 200 {
		s = ApplyEvidence(s, 1, 1)
	}
	if total := s.VerifiedPositive + s.VerifiedNegative; total > RecencyWindow+1e-9 {
		t.Fatalf("verified evidence not bounded by RecencyWindow: %v", total)
	}

	before := Score(s)
	after := Score(ApplyEvidence(s, 0, 1))
	if before-after < 0.05 {
		t.Fatalf("a fresh miss barely moved a long-correct word: %v -> %v", before, after)
	}
	if after >= before {
		t.Fatalf("a wrong answer did not lower the score: %v -> %v", before, after)
	}
}
