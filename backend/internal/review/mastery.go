package review

// masteryTargetStabilityDays is the FSRS stability (in days) at which a
// word is considered mastered -- roughly "FSRS would only re-show this
// ~twice a year." Deliberately not raw retrievability: retrievability
// resets to ~1.0 right after every successful review regardless of actual
// progress, which would make a poor "how well do I know this word" gauge.
// Stability grows monotonically with real progress instead.
const masteryTargetStabilityDays = 180

// MasteryScore normalizes FSRS stability against the mastery target,
// clamped to [0, 1].
func MasteryScore(stabilityDays float64) float64 {
	if stabilityDays <= 0 {
		return 0
	}
	score := stabilityDays / masteryTargetStabilityDays
	if score > 1 {
		return 1
	}
	return score
}

// StatusFor derives user_words.status from review progress: "new" before
// any review, "known" once mastery is reached, "learning" in between.
func StatusFor(reps int32, masteryScore float64) string {
	if reps == 0 {
		return "new"
	}
	if masteryScore >= 1 {
		return "known"
	}
	return "learning"
}
