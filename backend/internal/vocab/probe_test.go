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
	days := ProbeVerificationScheduleDays([]float64{0.5})
	if len(days) != 1 {
		t.Fatalf("len(days) = %d, want 1", len(days))
	}
	if days[0] != 0 {
		t.Errorf("boundary word schedule = %d days, want today (0)", days[0])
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
	wantEasy := ProbeVerificationIntervalDays(1) - probeVerificationMinDays
	if days[0] != wantEasy {
		t.Errorf("easy word schedule = %d days, want confidence interval shifted by %d days", days[0], probeVerificationMinDays)
	}
	if days[1] != 0 {
		t.Errorf("uncertain word schedule = %d days, want today (0)", days[1])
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
	if zone.MidpointRank != eligibleMaxRank {
		t.Errorf("MidpointRank = %d, want cap at populated rank %d", zone.MidpointRank, eligibleMaxRank)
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
	// and a midpoint rank at (or very near) theta's own rank.
	theta := math.Log(5000)
	zone := ComputeSeedZone(theta, 0.1, ProbeMaxRank)
	if zone.LowerBoundRank <= 0 {
		t.Fatalf("LowerBoundRank = 0, want > 0 for a confident high-theta estimate")
	}
	if zone.LowerBoundRank >= 5000 {
		t.Errorf("LowerBoundRank = %d, want conservatively below theta's point estimate (5000)", zone.LowerBoundRank)
	}
	if zone.MidpointRank < 4999 || zone.MidpointRank > 5001 {
		t.Errorf("MidpointRank = %d, want ~5000 (theta's own rank)", zone.MidpointRank)
	}
	if zone.LowerBoundRank >= zone.MidpointRank {
		t.Errorf("LowerBoundRank (%d) should be below MidpointRank (%d)", zone.LowerBoundRank, zone.MidpointRank)
	}

	// A wide standard error should shrink (or zero out) the confident
	// lower bound relative to a narrow one at the same theta, without
	// changing the midpoint (which doesn't depend on thetaSE).
	narrow := ComputeSeedZone(theta, 0.1, ProbeMaxRank)
	wide := ComputeSeedZone(theta, 3.0, ProbeMaxRank)
	if wide.LowerBoundRank > narrow.LowerBoundRank {
		t.Errorf("wide-SE LowerBoundRank (%d) should not exceed narrow-SE LowerBoundRank (%d)", wide.LowerBoundRank, narrow.LowerBoundRank)
	}
	if wide.MidpointRank != narrow.MidpointRank {
		t.Errorf("MidpointRank should be unaffected by thetaSE: wide=%d narrow=%d", wide.MidpointRank, narrow.MidpointRank)
	}
}

func TestComputeSeedZone_LowAbilityYieldsZeroBounds(t *testing.T) {
	// A user estimated to barely know the most frequent words at all
	// shouldn't have any rank confidently or graduated-seeded.
	zone := ComputeSeedZone(-5, 0.5, ProbeMaxRank)
	if zone.LowerBoundRank != 0 {
		t.Errorf("LowerBoundRank = %d, want 0 for a very low ability estimate", zone.LowerBoundRank)
	}
	if zone.MidpointRank != 0 {
		t.Errorf("MidpointRank = %d, want 0 for a very low ability estimate", zone.MidpointRank)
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
	if got := MasteryScoreForRank(zone.MidpointRank, zone, theta); math.Abs(got-0.5) > 0.02 {
		t.Errorf("MasteryScoreForRank(MidpointRank, ...) = %v, want ~0.5 (theta's own rank)", got)
	}

	// Mastery should decrease monotonically with rank once past the
	// certain lower-bound zone.
	prev := 1.0
	for rank := zone.LowerBoundRank + 1; rank <= zone.MidpointRank; rank += max((zone.MidpointRank-zone.LowerBoundRank)/20, 1) {
		got := MasteryScoreForRank(rank, zone, theta)
		if got > prev {
			t.Errorf("MasteryScoreForRank(%d) = %v, should not exceed the previous (easier) rank's %v", rank, got, prev)
		}
		prev = got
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
