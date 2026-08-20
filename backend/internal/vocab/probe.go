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
	DefaultProbeBatchSize = 50

	// probePseudowordFraction is the target share of a batch spent on
	// pseudowords -- the overclaiming-detection items (see irt.FalseAlarmRate).
	probePseudowordFraction = 0.4

	// SeedZoneCertaintyThreshold is the fitted P(know) required, at theta's
	// lower confidence bound, before a rank is included in the provisional
	// confidence zone (see ComputeSeedZone).
	SeedZoneCertaintyThreshold = 0.95

	// seedZoneZScore sets how conservative the lower confidence bound is.
	// Each seeded rank still keeps its raw Rasch probability for evidence and
	// scheduling; this bound only controls how far the zone extends.
	seedZoneZScore = 1.96

	// MaxAcceptableFalseAlarmRate: probe sessions whose pseudoword
	// false-alarm rate exceeds this are treated as low-confidence and skip
	// bulk seeding entirely, rather than trying to algebraically de-bias
	// theta from a handful of pseudoword responses.
	MaxAcceptableFalseAlarmRate = 0.30

	// probeCenterWindow bounds how far (on the log-rank scale) a repeat
	// probe's bands are narrowed around the persisted theta -- roughly a
	// 7x rank spread either side, wide enough to keep refining the
	// estimate without re-covering the whole 1-20000 range every time.
	probeCenterWindow = 2.0

	// ProbePriorStrength makes inferred coverage useful for bootstrap without
	// letting it outweigh more than two direct review observations.
	ProbePriorStrength = 2.0

	probeVerificationMinDays = 2
	probeVerificationMaxDays = 180
)

// Real/pseudoword item-type strings used in vocabv1.ProbeItem.item_type and
// vocab_probe_responses.item_type.
const (
	ProbeItemWord       = "word"
	ProbeItemPseudoword = "pseudoword"
)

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
// ability estimate. LowerBoundRank is the conservative confidence boundary;
// MidpointRank is theta's point-estimate rank (P(know)=0.5). The caller seeds
// up to MidpointRank, retains each word's raw probability as a bounded prior,
// and maps that probability to its own verification interval. Beyond
// MidpointRank the model gives better-than-even odds the word is unknown, so
// those words are left for organic reading-encounter saves.
type SeedZone struct {
	LowerBoundRank int32 // 0 if even rank 1 doesn't clear the certainty threshold
	MidpointRank   int32 // 0 if theta is at or below rank 1's difficulty
}

// ComputeSeedZone derives the seeding range from a fitted ability estimate
// (theta, thetaSE), capped to the populated dense probe rank scale.
func ComputeSeedZone(theta, thetaSE float64, maxRank int32) SeedZone {
	lowerBoundDifficulty := irt.DifficultyAtProbability(theta-seedZoneZScore*thetaSE, SeedZoneCertaintyThreshold)
	return SeedZone{
		LowerBoundRank: rankAtDifficulty(lowerBoundDifficulty, maxRank),
		MidpointRank:   rankAtDifficulty(theta, maxRank),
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
