package review

// MasteryTargetStabilityDays is the FSRS stability (in days) at which a
// word is considered mastered -- roughly "FSRS would only re-show this
// ~twice a year." Deliberately not raw retrievability: retrievability
// resets to ~1.0 right after every successful review regardless of actual
// progress, which would make a poor "how well do I know this word" gauge.
// Stability grows monotonically with real progress instead. Exported so
// internal/vocab's graduated probe seeding (see probe.go) can map a
// mastery_score it derives directly back into an equivalent stability,
// rather than duplicating this constant.
const MasteryTargetStabilityDays = 180

// MasteryScore normalizes FSRS stability against the mastery target,
// clamped to [0, 1].
func MasteryScore(stabilityDays float64) float64 {
	if stabilityDays <= 0 {
		return 0
	}
	score := stabilityDays / MasteryTargetStabilityDays
	if score > 1 {
		return 1
	}
	return score
}

// MasteryTier is one named band of mastery_score. Min is inclusive; a
// tier spans [Min, next tier's Min) except the last, which spans
// [Min, 1.0]. Ordered lowest-first so callers can walk it top-down (see
// StatusFor) or use it directly to build UI legends/filters.
type MasteryTier struct {
	Name string
	Min  float64
}

// MasteryTiers are the bands StatusFor derives "learning"/"familiar"/
// "strong"/"known" from. Deliberately finer than a single "known at
// mastery=1" cutoff (equivalent to MasteryTargetStabilityDays of review
// history) -- that left nearly every saved word sitting in "learning"
// indefinitely, with no visible progress until 180 days of stability was
// reached. Grading on these bands instead means mastery_score's steady
// climb is reflected in the status a user actually sees.
var MasteryTiers = []MasteryTier{
	{Name: "learning", Min: 0},
	{Name: "familiar", Min: 0.25},
	{Name: "strong", Min: 0.5},
	{Name: "known", Min: 0.8},
}

// StatusFor derives user_words.status from review progress: "new" before
// any review, otherwise whichever MasteryTiers band masteryScore falls
// into.
func StatusFor(reps int32, masteryScore float64) string {
	if reps == 0 {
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
