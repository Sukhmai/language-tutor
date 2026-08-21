package review

// MasteryTier is one named band of mastery_score. Min is inclusive; a
// tier spans [Min, next tier's Min) except the last, which spans
// [Min, 1.0]. Ordered lowest-first so callers can walk it top-down (see
// StatusFor) or use it directly to build UI legends/filters.
type MasteryTier struct {
	Name string
	Min  float64
}

// MasteryTiers are the bands StatusFor derives "learning"/"familiar"/
// "strong"/"known" from. Status is a presentation/read-model tier derived
// from the evidence model; it is intentionally independent from FSRS timing.
var MasteryTiers = []MasteryTier{
	{Name: "learning", Min: 0},
	// A probe-only score around 0.5 is an unresolved estimate, not enough
	// evidence to call a word familiar in learner-facing language.
	{Name: "familiar", Min: 0.60},
	{Name: "strong", Min: 0.75},
	{Name: "known", Min: 0.9},
}

// StatusFor derives user_words.status from the materialized mastery estimate.
// isNew is a card lifecycle fact, not a proxy for mastery or FSRS stability:
// probe-inferred words can have high provisional mastery while still being
// unverified, whereas a freshly saved word has no estimate yet.
func StatusFor(masteryScore float64, isNew bool) string {
	if isNew {
		return "new"
	}
	status := MasteryTiers[0].Name
	for _, tier := range MasteryTiers {
		if masteryScore >= tier.Min {
			status = tier.Name
		}
	}
	return status
}
