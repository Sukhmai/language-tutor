// Package mastery owns the evidence-derived knowledge estimate. It is
// deliberately independent from internal/review, whose FSRS wrapper only
// decides when a card should be shown again.
//
// The composite (the single number the dashboard shows) is a
// difficulty-weighted mean over per-skill posteriors, designed so that:
//
//   - a full-credit answer never lowers it and a wrong answer never raises it
//     (fixed skill membership + monotone per-skill posterior + fixed weights);
//   - harder skills move it more (DifficultyWeight);
//   - introducing a new skill does not move it -- a skill's first evidence row
//     is seeded with the word's current composite as its prior (see
//     SkillScore's fallbackProb and the SubmitAnswer call site), so it enters
//     the weighted mean at a value equal to the mean and only the triggering
//     answer shifts it.
package mastery

import "math"

const (
	SkillMeaningRecognition = "meaning_recognition"
	SkillCuedRecall         = "cued_recall"
	// SkillLegacyTypedRecognition is the pre-free-composition key. Historical
	// typed-translation answers used it when that exercise was mislabeled as
	// production; retaining the key avoids rewriting learner evidence.
	SkillLegacyTypedRecognition = "production"
	SkillProduction             = "free_composition"

	ModelVersion      = "beta-v4"
	ProbeModelVersion = "probe-v1"

	// Used only when a skill has neither a probe prior nor an inheritable
	// word composite (a hand-added word reviewed for the first time on its
	// only skill). Unverified words start below neutral rather than assuming
	// a coin-flip chance the learner already knows them.
	UnverifiedPriorProbability = 0.35
	UnverifiedPriorStrength    = 2.0

	// NewSkillPriorStrength is the pseudo-count weight given to the
	// inherited-composite prior when a skill is first exercised. Small enough
	// that a handful of real answers dominate it.
	NewSkillPriorStrength = 2.0

	// RecencyWindow caps the total verified evidence per skill. When a new
	// answer would push the total past it, the pre-existing evidence is
	// discounted to make room while the new answer enters at full weight
	// (see ApplyEvidence). Net effect: roughly the last RecencyWindow
	// answers drive the estimate, so a word answered hundreds of times still
	// responds to a fresh mistake instead of calcifying.
	RecencyWindow = 10.0
)

// State is the small sufficient-statistics snapshot persisted in word_mastery.
// ProvisionalProbability/Strength are the assessment (or inherited) prior.
// Verified weights are updated only by direct evidence such as a scheduled
// answer.
type State struct {
	ProvisionalProbability float64
	ProvisionalStrength    float64
	VerifiedPositive       float64
	VerifiedNegative       float64
}

// SkillState pairs a skill name with its State so Composite can apply the
// per-skill difficulty weight.
type SkillState struct {
	Skill string
	State
}

// DifficultyWeight is how much a skill contributes to the composite. This is
// the single knob for "harder skills count more"; per-skill evidence carries
// only source quality (see SourceWeight). Future skills slot in here.
func DifficultyWeight(skill string) float64 {
	switch skill {
	case SkillProduction:
		return 2.0
	case SkillCuedRecall, SkillLegacyTypedRecognition:
		return 1.5
	case SkillMeaningRecognition:
		return 1.0
	default:
		return 1.0
	}
}

// Evidence sources: which product or surface produced an evidence_events row.
// Every product that records learner evidence names itself with one of these
// (add a constant here when a new product starts writing evidence); see
// docs/learner-state-platform.md.
const (
	SourceScheduledReview = "scheduled_review"
	SourceVideoPractice   = "video_practice"
	SourceFreeComposition = "free_composition"
	SourcePassiveText     = "passive_text"
	SourceStorm           = "storm"
)

// KnownSkill reports whether skill is one the composite understands.
func KnownSkill(skill string) bool {
	switch skill {
	case SkillMeaningRecognition, SkillCuedRecall, SkillProduction, SkillLegacyTypedRecognition:
		return true
	}
	return false
}

// SourceWeight maps evidence provenance to strength. It is deliberately not
// about task difficulty -- that lives in DifficultyWeight. A passive text
// encounter is much weaker evidence than a deliberate scheduled answer.
func SourceWeight(source string) float64 {
	switch source {
	case SourcePassiveText:
		return 0.1
	default:
		return 1.0
	}
}

// hasSignal reports whether a state carries any prior or evidence. Empty rows
// (for example the meaning row created when a word is first saved) do not
// count toward the composite until they do.
func (s State) hasSignal() bool {
	return s.ProvisionalStrength > 0 || s.VerifiedPositive+s.VerifiedNegative > 0
}

// Composite is the cached overall word estimate shown by the dashboard: a
// difficulty-weighted mean of per-skill posteriors over skills that carry a
// prior or any evidence.
func Composite(skills []SkillState) float64 {
	var num, den float64
	for _, s := range skills {
		if !s.hasSignal() {
			continue
		}
		w := DifficultyWeight(s.Skill)
		num += w * SkillScore(s.State, 0)
		den += w
	}
	if den <= 0 {
		return 0
	}
	return clamp(num/den, 0, 1)
}

// SkillScore blends a prior with the retained direct-evidence window. The
// prior has its full configured strength before direct evidence, then fades
// smoothly to zero as that window fills. Consequently, a complete window of
// correct answers reaches 1.0, while a recent wrong answer immediately keeps
// the score below 1.0. fallbackProb is used only when a skill has no prior of
// its own: callers pass the word's current composite so a newly-introduced
// skill starts at the learner's established level for that word rather than a
// fixed baseline. Pass 0 for stored rows (which always carry a prior) to fall
// back to the unverified baseline defensively.
func SkillScore(state State, fallbackProb float64) float64 {
	pos, neg := state.VerifiedPositive, state.VerifiedNegative

	prob := state.ProvisionalProbability
	strength := state.ProvisionalStrength
	if strength <= 0 {
		strength = NewSkillPriorStrength
		if fallbackProb > 0 {
			prob = clamp(fallbackProb, 0, 1)
		} else {
			prob = UnverifiedPriorProbability
			strength = UnverifiedPriorStrength
		}
	}

	evidence := pos + neg
	if evidence <= 0 {
		return clamp(prob, 0, 1)
	}

	// ApplyEvidence caps evidence at RecencyWindow. Reducing the prior in
	// lockstep with the remaining capacity makes the transition continuous:
	// the prior is still useful for early answers, but cannot impose a ceiling
	// below 1.0 once the learner has filled the entire current evidence window.
	remaining := math.Max(RecencyWindow-evidence, 0) / RecencyWindow
	priorWeight := strength * remaining
	return clamp((prob*priorWeight+pos)/(priorWeight+evidence), 0, 1)
}

// Score is SkillScore with no inheritable prior. Retained for callers and
// tests that score a state in isolation.
func Score(state State) float64 {
	if !state.hasSignal() {
		return 0
	}
	return SkillScore(state, 0)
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

// ApplyEvidence folds one answer into the verified counts. When the counts
// are already at RecencyWindow, the existing evidence is discounted to make
// room for the new answer, which always enters at full weight -- so the
// estimate keeps tracking recent performance rather than freezing. This stays
// monotone: a full-credit answer never lowers SkillScore, a wrong one never
// raises it.
func ApplyEvidence(state State, outcome, weight float64) State {
	outcome = clamp(outcome, 0, 1)
	if weight <= 0 || math.IsNaN(weight) || math.IsInf(weight, 0) {
		return state
	}
	total := state.VerifiedPositive + state.VerifiedNegative
	if total > 0 && total+weight > RecencyWindow {
		k := (RecencyWindow - weight) / total
		if k < 0 {
			k = 0
		}
		state.VerifiedPositive *= k
		state.VerifiedNegative *= k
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
