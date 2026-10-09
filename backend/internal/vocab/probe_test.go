package vocab

import (
	"math"
	"testing"
)

func TestProbeBands_CoverFullRankRangeWithoutCenter(t *testing.T) {
	const maxRank = 13949
	bands := ProbeBands(nil, maxRank)
	if len(bands) != probeNumBands {
		t.Fatalf("len(bands) = %d, want %d", len(bands), probeNumBands)
	}
	if bands[0].MinRank != 1 {
		t.Errorf("first band MinRank = %d, want 1", bands[0].MinRank)
	}
	if bands[len(bands)-1].MaxRank != maxRank+1 {
		t.Errorf("last band MaxRank = %d, want %d", bands[len(bands)-1].MaxRank, maxRank+1)
	}
	for i := 1; i < len(bands); i++ {
		if bands[i].MinRank != bands[i-1].MaxRank {
			t.Errorf("band %d MinRank (%d) != band %d MaxRank (%d), bands must be contiguous", i, bands[i].MinRank, i-1, bands[i-1].MaxRank)
		}
		if bands[i].MaxRank <= bands[i].MinRank {
			t.Errorf("band %d is empty: MinRank=%d MaxRank=%d", i, bands[i].MinRank, bands[i].MaxRank)
		}
	}
}

func TestProbeVerificationScheduleDays_StartsToday(t *testing.T) {
	// The least-confident word in the batch is scheduled for today, not its
	// raw multi-day interval, whatever its absolute confidence.
	days := ProbeVerificationScheduleDays([]float64{0.95, 0.8, 0.66})
	if days[len(days)-1] != 0 {
		t.Errorf("weakest word schedule = %d days, want today (0)", days[len(days)-1])
	}
	// A single word is its own floor, so it also starts today.
	if got := ProbeVerificationScheduleDays([]float64{0.8})[0]; got != 0 {
		t.Errorf("lone word schedule = %d days, want today (0)", got)
	}
}

func TestProbeVerificationScheduleDaysCapsDailyLoad(t *testing.T) {
	probabilities := make([]float64, ProbeInitialReviewDailyLimit*3+1)
	for i := range probabilities {
		probabilities[i] = 0.5
	}

	days := ProbeVerificationScheduleDays(probabilities)
	counts := make(map[int32]int)
	for _, day := range days {
		counts[day]++
		if counts[day] > ProbeInitialReviewDailyLimit {
			t.Fatalf("day %d has %d cards, want at most %d", day, counts[day], ProbeInitialReviewDailyLimit)
		}
	}
	if days[0] != 0 || days[ProbeInitialReviewDailyLimit] != 1 {
		t.Errorf("first batches scheduled on days %d and %d, want days 0 and 1", days[0], days[ProbeInitialReviewDailyLimit])
	}
}

func TestProbeVerificationScheduleDaysPreservesSparseConfidenceIntervals(t *testing.T) {
	days := ProbeVerificationScheduleDays([]float64{1, 0.5})
	wantEasy := ProbeVerificationIntervalDays(1) - ProbeVerificationIntervalDays(0.5)
	if days[0] != wantEasy {
		t.Errorf("easy word schedule = %d days, want raw interval re-anchored to the batch's weakest word (%d)", days[0], wantEasy)
	}
	if days[1] != 0 {
		t.Errorf("uncertain word schedule = %d days, want today (0)", days[1])
	}
}

func TestProbeVerificationScheduleDays_WeakestSeededWordStartsToday(t *testing.T) {
	// A realistic seed batch spans p ~= 1 (rank 1) down to p ~= the seed
	// threshold (the boundary rank), ascending rank == descending confidence.
	probs := []float64{0.99, 0.9, 0.8, 0.7, ProvisionalSeedThreshold + 0.01, ProvisionalSeedThreshold}
	days := ProbeVerificationScheduleDays(probs)

	if days[len(days)-1] != 0 {
		t.Errorf("weakest seeded word scheduled %d days out, want today (0)", days[len(days)-1])
	}
	// Offsets stay ordered with confidence (more confident == later),
	// allowing for the daily-limit spill nudging ties apart.
	for i := 1; i < len(days); i++ {
		if days[i] > days[i-1] {
			t.Errorf("day[%d]=%d exceeds more-confident day[%d]=%d", i, days[i], i-1, days[i-1])
		}
	}
	if days[0] <= 0 || days[0] >= probeVerificationMaxDays {
		t.Errorf("most-confident word scheduled %d days out, want between 1 and %d", days[0], probeVerificationMaxDays)
	}
}

func TestProbeBands_NarrowsAroundCenterTheta(t *testing.T) {
	theta := math.Log(3000)
	narrowed := ProbeBands(&theta, ProbeMaxRank)
	full := ProbeBands(nil, ProbeMaxRank)

	if len(narrowed) >= len(full) {
		t.Errorf("narrowed bands (%d) should be fewer than full bands (%d)", len(narrowed), len(full))
	}
	for _, b := range narrowed {
		if b.MaxDifficulty < theta-probeCenterWindow || b.MinDifficulty > theta+probeCenterWindow {
			t.Errorf("band [%v,%v] doesn't overlap the window around theta=%v", b.MinDifficulty, b.MaxDifficulty, theta)
		}
	}
}

func TestProbeBands_ExtremeCenterFallsBackToFullRange(t *testing.T) {
	// A center far outside any real difficulty should fall back to the
	// full band set rather than return nothing to sample from.
	theta := 1000.0
	bands := ProbeBands(&theta, ProbeMaxRank)
	if len(bands) != probeNumBands {
		t.Errorf("len(bands) = %d, want fallback to full %d bands", len(bands), probeNumBands)
	}
}

func TestProbeBands_UsesActualEligiblePoolBound(t *testing.T) {
	const eligibleMaxRank = 13949
	bands := ProbeBands(nil, eligibleMaxRank)
	if got := bands[len(bands)-1].MaxRank; got != eligibleMaxRank+1 {
		t.Fatalf("last band MaxRank = %d, want %d", got, eligibleMaxRank+1)
	}

	zone := ComputeSeedZone(math.Log(eligibleMaxRank*10), 0.1, eligibleMaxRank)
	if zone.ProvisionalBoundaryRank != eligibleMaxRank {
		t.Errorf("ProvisionalBoundaryRank = %d, want cap at populated rank %d", zone.ProvisionalBoundaryRank, eligibleMaxRank)
	}
}

func TestBandItemCounts(t *testing.T) {
	realPerBand, pseudoPerBand := BandItemCounts(10, 50)
	if realPerBand < 1 || pseudoPerBand < 1 {
		t.Fatalf("expected at least 1 of each per band, got real=%d pseudo=%d", realPerBand, pseudoPerBand)
	}

	total := int(realPerBand+pseudoPerBand) * 10
	if total < 40 || total > 60 {
		t.Errorf("total items = %d, want roughly 50 (+/- band-rounding)", total)
	}

	pseudoFraction := float64(pseudoPerBand) / float64(realPerBand+pseudoPerBand)
	if pseudoFraction < 0.25 || pseudoFraction > 0.55 {
		t.Errorf("pseudoword fraction = %v, want roughly 0.4", pseudoFraction)
	}
}

func TestBandItemCounts_Degenerate(t *testing.T) {
	if real, pseudo := BandItemCounts(0, 50); real != 0 || pseudo != 0 {
		t.Errorf("BandItemCounts(0, 50) = (%d, %d), want (0, 0)", real, pseudo)
	}
	if real, pseudo := BandItemCounts(10, 0); real != 0 || pseudo != 0 {
		t.Errorf("BandItemCounts(10, 0) = (%d, %d), want (0, 0)", real, pseudo)
	}
}

func TestComputeSeedZone(t *testing.T) {
	// A confident, precise estimate (small SE) around a high theta should
	// yield a lower-bound rank well below the point estimate (conservative),
	// and a provisional boundary rank that's also below the raw point
	// estimate (evaluated at theta's lower confidence bound, at a threshold
	// above a coin flip) but above the stricter lower bound.
	theta := math.Log(5000)
	zone := ComputeSeedZone(theta, 0.1, ProbeMaxRank)
	if zone.LowerBoundRank <= 0 {
		t.Fatalf("LowerBoundRank = 0, want > 0 for a confident high-theta estimate")
	}
	if zone.LowerBoundRank >= 5000 {
		t.Errorf("LowerBoundRank = %d, want conservatively below theta's point estimate (5000)", zone.LowerBoundRank)
	}
	if zone.ProvisionalBoundaryRank >= 5000 {
		t.Errorf("ProvisionalBoundaryRank = %d, want below theta's raw point estimate (5000): seeding requires better than a 50/50 guess", zone.ProvisionalBoundaryRank)
	}
	if zone.LowerBoundRank >= zone.ProvisionalBoundaryRank {
		t.Errorf("LowerBoundRank (%d) should be below ProvisionalBoundaryRank (%d)", zone.LowerBoundRank, zone.ProvisionalBoundaryRank)
	}

	// A wide standard error should shrink both boundaries: each is evaluated
	// at a lower confidence bound of theta (z*thetaSE below the point
	// estimate), so a noisy or overclaiming-penalized session bulk-seeds
	// less rather than seeding the same amount regardless of confidence.
	narrow := ComputeSeedZone(theta, 0.1, ProbeMaxRank)
	wide := ComputeSeedZone(theta, 3.0, ProbeMaxRank)
	if wide.LowerBoundRank > narrow.LowerBoundRank {
		t.Errorf("wide-SE LowerBoundRank (%d) should not exceed narrow-SE LowerBoundRank (%d)", wide.LowerBoundRank, narrow.LowerBoundRank)
	}
	if wide.ProvisionalBoundaryRank > narrow.ProvisionalBoundaryRank {
		t.Errorf("wide-SE ProvisionalBoundaryRank (%d) should not exceed narrow-SE ProvisionalBoundaryRank (%d)", wide.ProvisionalBoundaryRank, narrow.ProvisionalBoundaryRank)
	}
}

func TestComputeSeedZone_ConservativeWhenNoisy(t *testing.T) {
	// At a cold-start standard error the z*SE discount must pull the
	// provisional boundary materially below the point-estimate ceiling
	// (exp(theta - logit(threshold))) -- that gap is what keeps a lucky or
	// unlucky first session from bulk-seeding wildly different counts.
	theta := math.Log(2500)
	ceiling := math.Exp(theta - math.Log(ProvisionalSeedThreshold/(1-ProvisionalSeedThreshold)))
	zone := ComputeSeedZone(theta, 0.4, ProbeMaxRank)

	if float64(zone.ProvisionalBoundaryRank) >= 0.65*ceiling {
		t.Errorf("noisy-session ProvisionalBoundaryRank = %d, want well below 0.65*ceiling (%.0f)", zone.ProvisionalBoundaryRank, 0.65*ceiling)
	}
	if float64(zone.ProvisionalBoundaryRank) <= 0.4*ceiling {
		t.Errorf("noisy-session ProvisionalBoundaryRank = %d collapsed too far below ceiling (%.0f)", zone.ProvisionalBoundaryRank, ceiling)
	}
	if zone.LowerBoundRank*3 >= zone.ProvisionalBoundaryRank {
		t.Errorf("LowerBoundRank (%d) should be far stricter than ProvisionalBoundaryRank (%d)", zone.LowerBoundRank, zone.ProvisionalBoundaryRank)
	}
}

func TestComputeSeedZone_GrowsAsSEShrinks(t *testing.T) {
	// Accumulated sessions shrink thetaSE, which must monotonically grow the
	// provisional zone toward -- but never past -- the point-estimate
	// ceiling. Each value matches the closed form exactly (mod truncation).
	theta := math.Log(2500)
	logit := math.Log(ProvisionalSeedThreshold / (1 - ProvisionalSeedThreshold))
	ceiling := int32(math.Exp(theta - logit))

	var prev int32
	for _, se := range []float64{0.45, 0.30, 0.20, 0.10, 0.02} {
		got := ComputeSeedZone(theta, se, ProbeMaxRank).ProvisionalBoundaryRank
		want := int32(math.Exp(theta - provisionalSeedZScore*se - logit))
		if diff := got - want; diff < -1 || diff > 1 {
			t.Errorf("se=%v: ProvisionalBoundaryRank=%d, want %d (+-1)", se, got, want)
		}
		if got <= prev {
			t.Errorf("se=%v: ProvisionalBoundaryRank=%d did not grow past the noisier estimate's %d", se, got, prev)
		}
		if got > ceiling {
			t.Errorf("se=%v: ProvisionalBoundaryRank=%d exceeded the point-estimate ceiling %d", se, got, ceiling)
		}
		prev = got
	}
}

func TestComputeSeedZone_LowAbilityYieldsZeroBounds(t *testing.T) {
	// A user estimated to barely know the most frequent words at all
	// shouldn't have any rank confidently or graduated-seeded.
	zone := ComputeSeedZone(-5, 0.5, ProbeMaxRank)
	if zone.LowerBoundRank != 0 {
		t.Errorf("LowerBoundRank = %d, want 0 for a very low ability estimate", zone.LowerBoundRank)
	}
	if zone.ProvisionalBoundaryRank != 0 {
		t.Errorf("ProvisionalBoundaryRank = %d, want 0 for a very low ability estimate", zone.ProvisionalBoundaryRank)
	}
}

func TestMasteryScoreForRank(t *testing.T) {
	theta := math.Log(5000)
	zone := ComputeSeedZone(theta, 0.5, ProbeMaxRank)

	if got := MasteryScoreForRank(1, zone, theta); got != 1.0 {
		t.Errorf("MasteryScoreForRank(1, ...) = %v, want 1.0 (well below lower bound)", got)
	}
	if zone.LowerBoundRank > 0 {
		if got := MasteryScoreForRank(zone.LowerBoundRank, zone, theta); got != 1.0 {
			t.Errorf("MasteryScoreForRank(LowerBoundRank, ...) = %v, want 1.0 (at the boundary, inclusive)", got)
		}
	}
	rankAtTheta := int32(math.Exp(theta))
	if got := MasteryScoreForRank(rankAtTheta, zone, theta); math.Abs(got-0.5) > 0.02 {
		t.Errorf("MasteryScoreForRank(rank at theta, ...) = %v, want ~0.5 (theta's own rank)", got)
	}

	// Mastery should decrease monotonically with rank once past the
	// certain lower-bound zone.
	prev := 1.0
	for rank := zone.LowerBoundRank + 1; rank <= zone.ProvisionalBoundaryRank; rank += max((zone.ProvisionalBoundaryRank-zone.LowerBoundRank)/20, 1) {
		got := MasteryScoreForRank(rank, zone, theta)
		if got > prev {
			t.Errorf("MasteryScoreForRank(%d) = %v, should not exceed the previous (easier) rank's %v", rank, got, prev)
		}
		prev = got
	}
}

func TestSplitProbeRounds(t *testing.T) {
	r1, r2 := SplitProbeRounds(50)
	if r1+r2 != 50 {
		t.Fatalf("SplitProbeRounds(50) = (%d, %d), want to sum to 50", r1, r2)
	}
	if r1 <= 0 || r2 <= 0 {
		t.Fatalf("SplitProbeRounds(50) = (%d, %d), want both positive", r1, r2)
	}

	// Odd totals shouldn't lose an item.
	if r1, r2 := SplitProbeRounds(51); r1+r2 != 51 {
		t.Errorf("SplitProbeRounds(51) = (%d, %d), want to sum to 51", r1, r2)
	}
}

func TestAdjustForFalseAlarmRate(t *testing.T) {
	theta, thetaSE := math.Log(3000), 0.4
	priorTheta, priorSE := math.Log(1000), 3.0

	// Ordinary noise below the baseline: untouched.
	if gotTheta, gotSE := AdjustForFalseAlarmRate(theta, thetaSE, 0.05, priorTheta, priorSE); gotTheta != theta || gotSE != thetaSE {
		t.Errorf("AdjustForFalseAlarmRate(0.05) = (%v, %v), want unchanged (%v, %v)", gotTheta, gotSE, theta, thetaSE)
	}

	// Moderate overclaiming: theta kept, SE inflated (not discarded).
	gotTheta, gotSE := AdjustForFalseAlarmRate(theta, thetaSE, 0.25, priorTheta, priorSE)
	if gotTheta != theta {
		t.Errorf("moderate overclaiming should keep theta = %v, got %v", theta, gotTheta)
	}
	if gotSE <= thetaSE {
		t.Errorf("moderate overclaiming should inflate thetaSE above %v, got %v", thetaSE, gotSE)
	}

	// Severe overclaiming: fit discarded outright, prior returned unchanged.
	if gotTheta, gotSE := AdjustForFalseAlarmRate(theta, thetaSE, 0.9, priorTheta, priorSE); gotTheta != priorTheta || gotSE != priorSE {
		t.Errorf("severe overclaiming = (%v, %v), want prior (%v, %v)", gotTheta, gotSE, priorTheta, priorSE)
	}
}

func TestProbeConfidenceAndVerificationInterval(t *testing.T) {
	theta := math.Log(2000)
	easy := ProbeConfidenceForRank(100, theta)
	boundary := ProbeConfidenceForRank(2000, theta)
	if easy <= boundary || boundary < 0.49 || boundary > 0.51 {
		t.Fatalf("probe confidences = easy %v, boundary %v; want easy > boundary ~= 0.5", easy, boundary)
	}
	if got := ProbeVerificationIntervalDays(boundary); got != 2 {
		t.Fatalf("boundary verification interval = %d, want 2 days", got)
	}
	if got := ProbeVerificationIntervalDays(easy); got <= 2 || got >= 180 {
		t.Fatalf("easy verification interval = %d, want between 2 and 180 days", got)
	}
	if got := ProbeVerificationIntervalDays(1); got != 180 {
		t.Fatalf("certain verification interval = %d, want 180 days", got)
	}
}

func TestProbePrecision(t *testing.T) {
	cases := []struct {
		se, want float64
	}{
		{ProbeColdStartSE, 0},     // no evidence beyond the prior
		{ProbeColdStartSE * 2, 0}, // inflated SE never goes negative
		{ProbeColdStartSE / 2, 0.5},
		{0, 1},
	}
	for _, c := range cases {
		if got := ProbePrecision(c.se); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("ProbePrecision(%v) = %v, want %v", c.se, got, c.want)
		}
	}
}
