// Package mastery owns the evidence-derived knowledge estimate. It is
// deliberately independent from internal/review, whose FSRS wrapper only
// decides when a card should be shown again.
package mastery

import "math"

const (
	SkillMeaningRecognition = "meaning_recognition"
	SkillCuedRecall         = "cued_recall"
	SkillProduction         = "production"

	ModelVersion      = "beta-v1"
	ProbeModelVersion = "probe-v1"

	// Unverified words are saved because they may be worth learning, so their
	// first direct review should start below neutral rather than assuming a
	// 50% chance that the learner already knows them. This fallback is used
	// only when no probe prior was persisted for the word.
	UnverifiedPriorProbability = 0.25
	UnverifiedPriorStrength    = 2.0
)

// State is the small sufficient-statistics snapshot persisted in word_mastery.
// ProvisionalProbability/Strength are the assessment prior. Verified weights
// are updated only by direct evidence such as a scheduled answer.
type State struct {
	ProvisionalProbability float64
	ProvisionalStrength    float64
	VerifiedPositive       float64
	VerifiedNegative       float64
}

// CompositeScore is the cached overall word estimate shown by the dashboard.
// Skills remain separate in storage, but the current product needs one compact
// read model for sorting and progress totals. Empty rows (for example, the
// meaning row created when a word is first saved) do not count until they have
// either a provisional prior or direct evidence.
func CompositeScore(states []State) float64 {
	var total float64
	var count int
	for _, state := range states {
		if state.ProvisionalStrength <= 0 && state.VerifiedPositive+state.VerifiedNegative <= 0 {
			continue
		}
		total += Score(state)
		count++
	}
	if count == 0 {
		return 0
	}
	return total / float64(count)
}

// EvidenceWeight maps task quality to evidence strength. These are deliberately
// conservative starting values; they can be recalibrated once outcome data
// accumulates without changing the storage model.
func EvidenceWeight(skill, source string) float64 {
	switch {
	case source == "scheduled_review" && skill == SkillProduction:
		return 1.5
	case source == "scheduled_review" && skill == SkillCuedRecall:
		return 1.0
	case source == "scheduled_review" && skill == SkillMeaningRecognition:
		return 0.5
	case source == "passive_text":
		return 0.1
	default:
		return 1.0
	}
}

// Score returns the posterior mean. A probe prior is not allowed to become
// thousands of synthetic successes: its strength is explicitly bounded by
// the assessment model. With direct evidence but no prior, use a conservative
// acquisition baseline rather than treating a saved word as equally likely to
// be known or unknown. One answer should move the estimate, but not settle it.
func Score(state State) float64 {
	if state.ProvisionalStrength <= 0 && state.VerifiedPositive+state.VerifiedNegative <= 0 {
		return 0
	}

	priorAlpha := state.ProvisionalProbability * state.ProvisionalStrength
	priorBeta := (1 - state.ProvisionalProbability) * state.ProvisionalStrength
	if state.ProvisionalStrength <= 0 {
		priorAlpha = UnverifiedPriorProbability * UnverifiedPriorStrength
		priorBeta = (1 - UnverifiedPriorProbability) * UnverifiedPriorStrength
	}

	total := priorAlpha + priorBeta + state.VerifiedPositive + state.VerifiedNegative
	if total <= 0 {
		return 0
	}
	return clamp((priorAlpha+state.VerifiedPositive)/total, 0, 1)
}

// VerifiedScore is the direct-evidence view. The bool distinguishes 0 from
// "not verified yet" for callers that want to expose that distinction.
func VerifiedScore(state State) (float64, bool) {
	total := state.VerifiedPositive + state.VerifiedNegative
	if total <= 0 {
		return 0, false
	}
	return (1 + state.VerifiedPositive) / (2 + total), true
}

func ApplyEvidence(state State, outcome, weight float64) State {
	outcome = clamp(outcome, 0, 1)
	if weight <= 0 || math.IsNaN(weight) || math.IsInf(weight, 0) {
		return state
	}
	state.VerifiedPositive += outcome * weight
	state.VerifiedNegative += (1 - outcome) * weight
	return state
}

func clamp(value, lo, hi float64) float64 {
	if value < lo {
		return lo
	}
	if value > hi {
		return hi
	}
	return value
}
