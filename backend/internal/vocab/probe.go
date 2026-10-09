package vocab

import (
	"math"

	"github.com/sukhmai/language-tutor/internal/vocab/irt"
)

const (
	// ProbeMaxRank is the product-level ceiling for a language's dense probe
	// rank scale. A populated probe_lexemes pool can be smaller after lexical
	// eligibility filtering; callers use the lesser of the two.
	ProbeMaxRank = 20000

	// probeNumBands matches NUM_BANDS in
	// analyzer/scripts/build_pseudoword_dict.py: pseudowords are generated
	// in exactly this many log-spaced bands, so sampling must use the same
	// number of bands for a pseudoword difficulty-range query to reliably
	// land on a band that has rows.
	probeNumBands = 10

	// DefaultProbeBatchSize is used when the client doesn't specify one.
	// Sized to keep the single-session standard error (and so the run-to-run
	// swing in the seeded count for a cold start) down -- thetaSE shrinks
	// with 1/sqrt(items), split across ProbeTotalRounds.
	DefaultProbeBatchSize = 80

	// ProbeTotalRounds: a probe session is split into this many
	// server-orchestrated rounds (see SplitProbeRounds). Round 1 samples
	// broadly across the whole rank range; the server then fits an interim,
	// never-persisted estimate from round 1's responses alone and uses it to
	// center round 2's bands, concentrating the second half of the item
	// budget where it's actually informative for this user instead of
	// spreading the whole budget thinly across the full range in one shot.
	ProbeTotalRounds = 2

	// probePseudowordFraction is the target share of a batch spent on
	// pseudowords -- the overclaiming-detection items (see irt.FalseAlarmRate).
	probePseudowordFraction = 0.4

	// SeedZoneCertaintyThreshold is the fitted P(know) required, evaluated at
	// theta's lower confidence bound (theta - certaintySeedZScore*thetaSE),
	// before a rank enters the confidently-known zone (ComputeSeedZone's
	// LowerBoundRank), whose words are seeded with mastery floored to 1.
	SeedZoneCertaintyThreshold = 0.95

	// ProvisionalSeedThreshold is the fitted P(know) required, evaluated at
	// theta's lower confidence bound (theta - provisionalSeedZScore*thetaSE),
	// before a rank enters the *provisional* bulk-seed zone (ComputeSeedZone's
	// ProvisionalBoundaryRank). Set well above a 50/50 coin flip so a
	// bulk-seeded word is genuinely more likely known than not, but
	// deliberately below review.MasteryTiers' "strong" floor: a provisional
	// seed only ever adds a vocabulary row plus a verification card, never
	// asserts mastery, so the verification pass -- not this threshold -- is
	// the real guard against a false positive. The lower bar keeps repeat
	// probes growing the seeded set instead of plateauing a factor of
	// logit(threshold) below the ability estimate.
	ProvisionalSeedThreshold = 0.60

	// provisionalSeedZScore discounts the provisional boundary by this many
	// standard errors of the ability estimate: a noisy session (a cold first
	// probe, or an overclaiming-penalized one) bulk-seeds a conservative
	// lower bound rather than the point-estimate zone, and repeat sessions
	// that shrink thetaSE unlock more of it. ~1.3 is roughly a one-sided 90%
	// bound -- the seeded count should exceed the learner's true known
	// vocabulary no more than ~10% of the time.
	provisionalSeedZScore = 1.3

	// certaintySeedZScore is the stricter discount for the mastery-floored
	// LowerBoundRank tier -- a ~95% one-sided bound, since those words are
	// seeded as known outright rather than as a verification prompt.
	certaintySeedZScore = 1.96

	// MinSeedPosShare is how much of a lemma's corpus occurrences a pos must
	// account for before a Yes/No answer is credited to that lexeme too.
	//
	// The probe shows a bare spelling, so it cannot say which pos the learner
	// recognized. For a function word that is one lexical item wearing several
	// UD tags -- "que" is SCONJ ~70% / PRON ~30%, "todo" splits DET/PRON
	// almost evenly -- knowing the spelling means knowing both, and crediting
	// only one leaves the rest permanently unknown in the reader. For a
	// genuine homograph it does not: "sobre" is overwhelmingly the
	// preposition, and its "envelope" noun is a different word that happens to
	// be spelled the same.
	//
	// Corpus share separates the two without a hand-maintained list of
	// function words, because the second reading of a homograph is rare
	// exactly where it is a different word. The shares are what the *same*
	// spaCy model emits, so this is calibrated against the tags real tokens
	// will actually carry rather than against a dictionary's pos inventory.
	//
	// Measured over a 95M-token sample, the two populations separate cleanly
	// around here. Real alternate readings sit far above: que/PRON 0.30,
	// todo/PRON 0.44, ese/DET 0.34, bajo/ADJ 0.28, otro/PRON 0.26. Homograph
	// nouns and tagger noise sit far below: bajo/PROPN 0.014, sobre/NOUN
	// "envelope" 0.006, ser/NOUN "a being" 0.003.
	//
	// The 0.02-0.05 band is genuinely mixed and is why this is not lower --
	// it holds mucho/PRON "a lot" and nada/ADV "not at all", which we would
	// like, but equally poder/NOUN "power" and dónde/NOUN, which would be
	// false claims. Lowering trades misses for over-claims at roughly one
	// for one, over ~18 lexemes in a top-2000 seed zone. mucho/PRON (0.039)
	// is the notable miss; its DET and ADV readings still cover 96% of that
	// lemma's occurrences, so little text is affected.
	//
	// The primary lexeme is seeded regardless, so no lemma depends on
	// clearing this floor, and verification cards go to the primary only --
	// a false positive here adds a vocabulary row, never a practice prompt.
	MinSeedPosShare = 0.05

	// ProbeColdStartSE is the standard error of the default ability prior for a
	// learner with no earlier probe, N(ln(1100), 1.5): mildly informative rather
	// than a near-flat N(ln(1000), 3.0). The tighter SE pulls a noisy cold-start
	// fit toward the population center so a single lucky/unlucky session can't
	// swing the seeded count as far; genuine outliers still move off it within a
	// session or two.
	ProbeColdStartSE = 1.5

	// ProbeMinPseudowordsForFalseAlarm is how many pseudoword answers an
	// in-progress estimate needs before AdjustForFalseAlarmRate is applied to
	// it. One claimed fake out of one answered is a 100% rate, which would
	// hard-reject the fit and snap the live meter back to the prior.
	ProbeMinPseudowordsForFalseAlarm = 3

	// FalseAlarmBaselineRate is the false-alarm rate treated as ordinary
	// guessing noise, below which a session's fit is trusted as-is.
	FalseAlarmBaselineRate = 0.10

	// FalseAlarmHardRejectRate: above this, overclaiming is severe enough
	// (essentially random tapping) that the fit is discarded outright and
	// the prior is kept unchanged, rather than merely down-weighted.
	FalseAlarmHardRejectRate = 0.50

	// falseAlarmSEInflationFactor scales how much a false-alarm rate between
	// the baseline and the hard-reject ceiling inflates thetaSE (see
	// AdjustForFalseAlarmRate). Widening thetaSE -- rather than discarding
	// the fit outright -- lets ComputeSeedZone's confidence-scaled boundary
	// naturally shrink what gets bulk-seeded, proportional to how much this
	// session's evidence should actually be trusted.
	falseAlarmSEInflationFactor = 3.0

	// probeCenterWindow bounds how far (on the log-rank scale) a repeat
	// probe's bands are narrowed around the persisted theta -- roughly a
	// 7x rank spread either side, wide enough to keep refining the
	// estimate without re-covering the whole 1-20000 range every time.
	probeCenterWindow = 2.0

	// ProbePriorStrength makes inferred coverage useful for bootstrap without
	// letting it outweigh more than two direct review observations.
	ProbePriorStrength = 2.0

	// ProbeInitialReviewDailyLimit keeps the first verification pass small
	// enough to feel like an invitation to practice rather than a backlog.
	// This only applies to cards seeded by the vocabulary probe; after the
	// first answer, the normal FSRS schedule takes over.
	ProbeInitialReviewDailyLimit = 25

	probeVerificationMinDays = 2
	probeVerificationMaxDays = 180
)

// Real/pseudoword item-type strings used in vocabv1.ProbeItem.item_type and
// vocab_probe_responses.item_type.
const (
	ProbeItemWord       = "word"
	ProbeItemPseudoword = "pseudoword"
)

// ProbePrecision turns an ability standard error into the 0-1 "estimate
// precision" shown to learners: the share of a cold-start learner's
// uncertainty (ProbeColdStartSE) that the evidence has removed.
func ProbePrecision(thetaSE float64) float64 {
	return math.Max(0, math.Min(1, 1-thetaSE/ProbeColdStartSE))
}

// ProbeBand is one log-spaced rank/difficulty band to sample real words
// and pseudowords from. MaxRank is exclusive. Mirrors the band edges
// analyzer/scripts/build_pseudoword_dict.py used to generate pseudowords,
// so a difficulty-range query against a band reliably finds the
// pseudowords generated for it.
type ProbeBand struct {
	MinRank       int32
	MaxRank       int32 // exclusive
	MinDifficulty float64
	MaxDifficulty float64
}

// ProbeBands returns the bands to sample a probe batch from over maxRank,
// the actual populated dense rank scale. When centerTheta is non-nil (a
// repeat probe with a persisted ability estimate -- see StartVocabProbe),
// the bands are narrowed to those overlapping a window around it, so a
// repeat session spends its budget refining the estimate instead of
// re-covering the whole range.
func ProbeBands(centerTheta *float64, maxRank int32) []ProbeBand {
	return ProbeBandsWithUncertainty(centerTheta, probeCenterWindow/2, maxRank)
}

// ProbeBandsWithUncertainty narrows repeat probes in proportion to the
// posterior standard error. As repeated sessions add evidence, the window
// contracts around the ability estimate while retaining a floor for genuine
// learning or an initially imperfect estimate.
func ProbeBandsWithUncertainty(centerTheta *float64, thetaSE float64, maxRank int32) []ProbeBand {
	if maxRank <= 0 {
		return nil
	}
	if maxRank > ProbeMaxRank {
		maxRank = ProbeMaxRank
	}
	numBands := min(probeNumBands, int(maxRank))
	bands := logSpacedBands(maxRank, numBands)
	if centerTheta == nil {
		return bands
	}

	window := max(0.75, min(probeCenterWindow, 2*thetaSE))
	lo, hi := *centerTheta-window, *centerTheta+window
	narrowed := make([]ProbeBand, 0, len(bands))
	for _, b := range bands {
		if b.MaxDifficulty >= lo && b.MinDifficulty <= hi {
			narrowed = append(narrowed, b)
		}
	}
	if len(narrowed) == 0 {
		return bands
	}
	return narrowed
}

func logSpacedBands(maxRank int32, numBands int) []ProbeBand {
	bands := make([]ProbeBand, 0, numBands)
	logMax := math.Log(float64(maxRank))
	start := int32(1)
	for i := 1; i <= numBands; i++ {
		end := maxRank + 1
		if i != numBands {
			end = int32(math.Round(math.Exp(logMax * float64(i) / float64(numBands))))
			if end <= start {
				end = start + 1
			}
		}
		bands = append(bands, ProbeBand{
			MinRank:       start,
			MaxRank:       end,
			MinDifficulty: math.Log(float64(start)),
			MaxDifficulty: math.Log(float64(end)),
		})
		start = end
	}
	return bands
}

// BandItemCounts splits a target batch size across numBands bands,
// returning how many real-word and how many pseudoword items to draw per
// band so the total is approximately batchSize with pseudowords at
// roughly probePseudowordFraction of it. At least one of each per band.
func BandItemCounts(numBands int, batchSize int32) (realPerBand, pseudoPerBand int32) {
	if numBands <= 0 || batchSize <= 0 {
		return 0, 0
	}
	pseudoTotal := int32(math.Round(float64(batchSize) * probePseudowordFraction))
	realTotal := batchSize - pseudoTotal

	realPerBand = max(realTotal/int32(numBands), 1)
	pseudoPerBand = max(pseudoTotal/int32(numBands), 1)
	return realPerBand, pseudoPerBand
}

// SeedZone bounds the provisional-confidence range derived from a fitted
// ability estimate. LowerBoundRank is the conservative confidence boundary
// (SeedZoneCertaintyThreshold); ProvisionalBoundaryRank is a second,
// less-strict confidence boundary (ProvisionalSeedThreshold) -- each is the
// rank at which the fitted P(know) hits its threshold when evaluated at a
// lower confidence bound of theta (see ComputeSeedZone), so both shrink
// automatically when thetaSE is large (a short or overclaiming-penalized
// session) and expand back toward the point-estimate boundary as repeat
// probes tighten thetaSE. The caller seeds up to ProvisionalBoundaryRank,
// retains each word's raw probability as a bounded prior, and maps that
// probability to its own verification interval. Beyond ProvisionalBoundaryRank
// the model isn't even confident to ProvisionalSeedThreshold that the word
// is known, so those words are left for organic reading-encounter saves.
type SeedZone struct {
	LowerBoundRank          int32 // 0 if even rank 1 doesn't clear the certainty threshold
	ProvisionalBoundaryRank int32 // 0 if even rank 1 doesn't clear the provisional threshold
}

// ComputeSeedZone derives the seeding range from a fitted ability estimate
// (theta, thetaSE), capped to the populated dense probe rank scale. Both
// boundaries are evaluated at a lower confidence bound of theta rather than
// its point estimate -- provisionalSeedZScore / certaintySeedZScore standard
// errors below -- so a noisy estimate seeds conservatively and accumulated
// sessions that shrink thetaSE expand the zone toward the point-estimate
// boundary. Each seeded word still keeps its own raw Rasch probability (via
// ProbePosteriorConfidenceForRank) for its mastery prior and verification
// interval; this only sets how far the zone extends.
func ComputeSeedZone(theta, thetaSE float64, maxRank int32) SeedZone {
	lowerBoundDifficulty := irt.DifficultyAtProbability(theta-certaintySeedZScore*thetaSE, SeedZoneCertaintyThreshold)
	provisionalDifficulty := irt.DifficultyAtProbability(theta-provisionalSeedZScore*thetaSE, ProvisionalSeedThreshold)
	return SeedZone{
		LowerBoundRank:          rankAtDifficulty(lowerBoundDifficulty, maxRank),
		ProvisionalBoundaryRank: rankAtDifficulty(provisionalDifficulty, maxRank),
	}
}

// SplitProbeRounds divides a session's total item budget across
// ProbeTotalRounds rounds, as evenly as possible (any remainder goes to the
// later round, which is sampled with more targeted information from the
// earlier round's interim fit and so benefits more from the extra item).
func SplitProbeRounds(totalBatchSize int32) (round1, round2 int32) {
	round1 = totalBatchSize / 2
	round2 = totalBatchSize - round1
	return round1, round2
}

// AdjustForFalseAlarmRate replaces a hard accept/discard cliff on pseudoword
// overclaiming with a proportional confidence penalty: ordinary noise below
// FalseAlarmBaselineRate is untouched, moderate overclaiming inflates
// thetaSE (which ComputeSeedZone's confidence-scaled boundary then
// automatically shrinks bulk-seeding around), and only severe overclaiming
// (above FalseAlarmHardRejectRate, essentially random tapping) discards the
// fit outright and keeps the prior. Unlike the old cliff, the prior is still
// always returned as a valid (theta, thetaSE) pair -- callers should persist
// it regardless of branch, so a session always leaves behind an ability
// estimate for the next session to refine rather than resetting to no
// estimate at all.
func AdjustForFalseAlarmRate(theta, thetaSE, falseAlarmRate, priorTheta, priorSE float64) (float64, float64) {
	switch {
	case falseAlarmRate > FalseAlarmHardRejectRate:
		return priorTheta, priorSE
	case falseAlarmRate > FalseAlarmBaselineRate:
		inflation := 1 + falseAlarmSEInflationFactor*(falseAlarmRate-FalseAlarmBaselineRate)
		return theta, thetaSE * inflation
	default:
		return theta, thetaSE
	}
}

func rankAtDifficulty(difficulty float64, maxRank int32) int32 {
	if difficulty <= 0 || maxRank <= 0 {
		return 0
	}
	rank := math.Exp(difficulty)
	if rank > float64(maxRank) {
		rank = float64(maxRank)
	}
	return int32(rank)
}

// MasteryScoreForRank is retained for legacy callers/tests that need the old
// graduated score. New probe seeding should use ProbeConfidenceForRank so
// even the easiest words remain distinguishable from certainty.
func MasteryScoreForRank(rank int32, zone SeedZone, theta float64) float64 {
	if rank <= zone.LowerBoundRank {
		return 1.0
	}
	return irt.ProbKnow(theta, math.Log(float64(rank)))
}

// ProbeConfidenceForRank is the raw Rasch probability used as a provisional
// prior. Unlike MasteryScoreForRank, it intentionally does not floor the
// easiest words to 1: scheduling and evidence need to retain the distinction
// between "very likely" and "certain".
func ProbeConfidenceForRank(rank int32, theta float64) float64 {
	if rank <= 0 {
		return 0
	}
	return irt.ProbKnow(theta, math.Log(float64(rank)))
}

// ProbePosteriorConfidenceForRank integrates over ability uncertainty rather
// than treating theta as exact. The logistic-normal approximation naturally
// softens borderline inferred statuses until repeat probes tighten thetaSE.
func ProbePosteriorConfidenceForRank(rank int32, theta, thetaSE float64) float64 {
	if rank <= 0 {
		return 0
	}
	denominator := math.Sqrt(1 + math.Pi*thetaSE*thetaSE/8)
	return irt.ProbKnow((theta-math.Log(float64(rank)))/denominator, 0)
}

// ProbeVerificationIntervalDays maps provisional confidence to a nonlinear
// verification interval. Words near the 50% boundary are the most uncertain
// and should be checked soon; very easy words can wait much longer.
func ProbeVerificationIntervalDays(probability float64) int32 {
	if probability < 0.5 {
		probability = 0.5
	}
	if probability > 1 {
		probability = 1
	}
	x := 2*probability - 1
	days := float64(probeVerificationMinDays) +
		float64(probeVerificationMaxDays-probeVerificationMinDays)*x*x
	return int32(math.Round(days))
}

// ProbeVerificationScheduleDays turns the confidence-derived verification
// intervals into a learner-friendly first-pass schedule. The confidence
// interval sets the relative spacing between words; its absolute floor is
// re-anchored to the least-confident word actually in this batch so that
// word starts today rather than its raw multi-day interval. ComputeSeedZone's
// lower-confidence-bound cutoff means the weakest seeded word sits well above
// ProvisionalSeedThreshold on a noisy (cold) session and only approaches it
// as thetaSE shrinks, so a fixed floor would strand the weakest words days
// out. Cards are spilled into later days when a day reaches
// ProbeInitialReviewDailyLimit.
//
// probabilities must be in the same order as the probe lexemes being seeded
// (currently ascending dense rank). The function deliberately returns offsets
// rather than timestamps so callers can use one exact schedule for both the
// user-word cache and the review card.
func ProbeVerificationScheduleDays(probabilities []float64) []int32 {
	if len(probabilities) == 0 {
		return nil
	}

	floor := int(ProbeVerificationIntervalDays(probabilities[0]))
	for _, p := range probabilities[1:] {
		if d := int(ProbeVerificationIntervalDays(p)); d < floor {
			floor = d
		}
	}

	result := make([]int32, len(probabilities))
	countsByDay := make(map[int]int)
	for i, probability := range probabilities {
		baseDay := max(int(ProbeVerificationIntervalDays(probability))-floor, 0)

		day := baseDay
		for countsByDay[day] >= ProbeInitialReviewDailyLimit {
			day++
		}
		countsByDay[day]++
		result[i] = int32(day)
	}
	return result
}
