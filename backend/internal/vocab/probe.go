package vocab

import (
	"math"

	"github.com/sukhmai/language-tutor/internal/vocab/irt"
)

const (
	// ProbeMaxRank matches build_pseudoword_dict.py's MAX_RANK and the old
	// assessmentInitialHighRank -- translation/frequency coverage and
	// relevance both drop off past this.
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
	// lower confidence bound, before a rank is treated as certain enough
	// to seed outright at mastery_score=1 (see ComputeSeedZone).
	SeedZoneCertaintyThreshold = 0.95

	// seedZoneZScore sets how conservative the "certain" lower bound is --
	// 1.96 is a ~95% one-sided confidence bound. Below this bound, mastery
	// is set flat to 1; between it and the point estimate (theta itself),
	// mastery tapers continuously via the Rasch curve instead of a second
	// hard cutoff -- see ComputeSeedZone and MasteryScoreForRank.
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

// ProbeBands returns the bands to sample a probe batch from. When
// centerTheta is non-nil (a repeat probe with a persisted ability
// estimate -- see StartVocabProbe), the bands are narrowed to those
// overlapping a window around it, so a repeat session spends its budget
// refining the estimate instead of re-covering the whole range.
func ProbeBands(centerTheta *float64) []ProbeBand {
	bands := logSpacedBands(ProbeMaxRank, probeNumBands)
	if centerTheta == nil {
		return bands
	}

	lo, hi := *centerTheta-probeCenterWindow, *centerTheta+probeCenterWindow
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

// SeedZone bounds the graduated known-word seeding range derived from a
// fitted ability estimate. Below LowerBoundRank, the model is confident
// enough (SeedZoneCertaintyThreshold at theta's lower confidence bound)
// to treat as fully known outright: mastery_score=1. Between
// LowerBoundRank and MidpointRank (theta's own point-estimate rank,
// P(know)=0.5), mastery tapers continuously via the Rasch curve itself
// instead of a second hard cutoff -- see MasteryScoreForRank. Beyond
// MidpointRank the model gives better-than-even odds the word is
// *unknown*, so nothing is seeded there; those words are left for organic
// reading-encounter saves instead of a probe-driven guess.
//
// Stacking a single hard "confident" cutoff (as this used to be) throws
// away most of what the probe actually learned: the cutoff alone can end
// up an order of magnitude below the point estimate for a modest batch
// size, so a user who really does know ~2000 words might only see the
// top ~30 marked known. Seeding the graduated zone up to the midpoint
// keeps that information instead of discarding it, at the cost of lower
// per-word confidence near the midpoint -- which MasteryScoreForRank
// reflects in the mastery_score/schedule it returns, not in whether the
// word gets seeded at all.
type SeedZone struct {
	LowerBoundRank int32 // 0 if even rank 1 doesn't clear the certainty threshold
	MidpointRank   int32 // 0 if theta is at or below rank 1's difficulty
}

// ComputeSeedZone derives the seeding range from a fitted ability
// estimate (theta, thetaSE).
func ComputeSeedZone(theta, thetaSE float64) SeedZone {
	lowerBoundDifficulty := irt.DifficultyAtProbability(theta-seedZoneZScore*thetaSE, SeedZoneCertaintyThreshold)
	return SeedZone{
		LowerBoundRank: rankAtDifficulty(lowerBoundDifficulty),
		MidpointRank:   rankAtDifficulty(theta),
	}
}

func rankAtDifficulty(difficulty float64) int32 {
	if difficulty <= 0 {
		return 0
	}
	rank := math.Exp(difficulty)
	if rank > ProbeMaxRank {
		rank = ProbeMaxRank
	}
	return int32(rank)
}

// MasteryScoreForRank returns the mastery_score to seed for a lemma at
// the given rank within zone: 1.0 (fully known) at or below the zone's
// conservative lower-bound rank, otherwise the Rasch model's raw P(know)
// at theta -- which is exactly 0.5 at MidpointRank and decreases beyond
// it. Callers should only seed ranks up to and including MidpointRank;
// behavior past it is left well-defined (still returns the raw
// probability) but isn't meant to be used.
func MasteryScoreForRank(rank int32, zone SeedZone, theta float64) float64 {
	if rank <= zone.LowerBoundRank {
		return 1.0
	}
	return irt.ProbKnow(theta, math.Log(float64(rank)))
}
