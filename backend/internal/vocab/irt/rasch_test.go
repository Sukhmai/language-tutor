package irt

import (
	"math"
	"math/rand"
	"testing"
)

// syntheticResponses generates responses drawn from the exact Rasch model
// at trueTheta, so FitTheta has a known target to recover.
func syntheticResponses(trueTheta float64, difficulties []float64, seed int64) []Response {
	rng := rand.New(rand.NewSource(seed))
	responses := make([]Response, len(difficulties))
	for i, d := range difficulties {
		p := ProbKnow(trueTheta, d)
		responses[i] = Response{Difficulty: d, Known: rng.Float64() < p}
	}
	return responses
}

func evenlySpaced(low, high float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = low + (high-low)*float64(i)/float64(n-1)
	}
	return out
}

func TestFitTheta_RecoversKnownAbility(t *testing.T) {
	trueTheta := math.Log(3000) // pretends the user knows roughly the top 3000 words
	difficulties := evenlySpaced(math.Log(1), math.Log(20000), 200)

	responses := syntheticResponses(trueTheta, difficulties, 1)
	theta, se, ok := FitTheta(responses)
	if !ok {
		t.Fatalf("FitTheta returned ok=false for well-mixed responses")
	}
	if math.Abs(theta-trueTheta) > 0.6 {
		t.Errorf("theta = %v, want within 0.6 of %v", theta, trueTheta)
	}
	if se <= 0 {
		t.Errorf("se = %v, want > 0", se)
	}
}

func TestFitTheta_StandardErrorShrinksWithMoreItems(t *testing.T) {
	trueTheta := math.Log(3000)

	small := evenlySpaced(math.Log(1), math.Log(20000), 10)
	large := evenlySpaced(math.Log(1), math.Log(20000), 200)

	_, seSmall, okSmall := FitTheta(syntheticResponses(trueTheta, small, 2))
	_, seLarge, okLarge := FitTheta(syntheticResponses(trueTheta, large, 2))
	if !okSmall || !okLarge {
		t.Fatalf("expected both fits to succeed: okSmall=%v okLarge=%v", okSmall, okLarge)
	}
	if seLarge >= seSmall {
		t.Errorf("se with 200 items (%v) should be smaller than with 10 items (%v)", seLarge, seSmall)
	}
}

func TestFitTheta_HardKnownEasyUnknown(t *testing.T) {
	// A clean threshold on the difficulty scale itself (log-spaced, same
	// distribution stratified sampling produces): everything easier known,
	// everything harder unknown. theta should land near the threshold.
	threshold := math.Log(100)
	difficulties := evenlySpaced(math.Log(1), math.Log(20000), 200)
	responses := make([]Response, len(difficulties))
	for i, d := range difficulties {
		responses[i] = Response{Difficulty: d, Known: d <= threshold}
	}

	theta, _, ok := FitTheta(responses)
	if !ok {
		t.Fatalf("FitTheta returned ok=false")
	}
	if math.Abs(theta-threshold) > 0.1 {
		t.Errorf("theta = %v, want within 0.1 of threshold %v", theta, threshold)
	}
}

func TestFitTheta_Degenerate(t *testing.T) {
	cases := []struct {
		name      string
		responses []Response
	}{
		{"empty", nil},
		{"all known", []Response{{Difficulty: 1, Known: true}, {Difficulty: 5, Known: true}}},
		{"all unknown", []Response{{Difficulty: 1, Known: false}, {Difficulty: 5, Known: false}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, ok := FitTheta(tc.responses)
			if ok {
				t.Errorf("FitTheta(%v) returned ok=true, want false for degenerate input", tc.name)
			}
		})
	}
}

func TestPosterior_RecoversKnownAbility(t *testing.T) {
	trueTheta := math.Log(3000)
	difficulties := evenlySpaced(math.Log(1), math.Log(20000), 200)
	responses := syntheticResponses(trueTheta, difficulties, 3)

	theta, se, ok := Posterior(math.Log(1000), 3.0, responses)
	if !ok {
		t.Fatalf("Posterior returned ok=false for well-mixed responses")
	}
	if math.Abs(theta-trueTheta) > 0.6 {
		t.Errorf("theta = %v, want within 0.6 of %v", theta, trueTheta)
	}
	if se <= 0 {
		t.Errorf("se = %v, want > 0", se)
	}
}

// TestPosterior_HomogeneousResponsesStayBounded exercises a batch whose
// real-word responses are all the same relative to a wide prior -- e.g. a
// true beginner answering "unknown" to every sampled word, or a very
// advanced learner answering "known" to all of them. Before maxNewtonStep
// damping, this pushed every item's P(know) toward 0 or 1, collapsing the
// Hessian toward just the prior's curvature and sending the unclamped
// Newton-Raphson step wildly past the optimum -- oscillating between
// extreme highs and lows instead of converging (observed in practice as a
// fitted theta around -155 for a session that should have landed well
// within the 1-20000 rank scale). A damped fit should land on the correct
// side of the prior and stay within a sane multiple of the actual
// difficulty range, never blowing up like that.
func TestPosterior_HomogeneousResponsesStayBounded(t *testing.T) {
	difficulties := evenlySpaced(math.Log(1), math.Log(20000), 20)
	priorMean, priorSE := math.Log(1000), 3.0

	allUnknown := make([]Response, len(difficulties))
	for i, d := range difficulties {
		allUnknown[i] = Response{Difficulty: d, Known: false}
	}
	theta, _, ok := Posterior(priorMean, priorSE, allUnknown)
	if !ok {
		t.Fatalf("Posterior(all unknown) returned ok=false")
	}
	if theta >= priorMean {
		t.Errorf("all-unknown theta = %v, want below the prior (%v)", theta, priorMean)
	}
	if math.Abs(theta) > 20 {
		t.Errorf("all-unknown theta = %v, want a bounded estimate (|theta| <= 20), not a diverged/oscillated value", theta)
	}

	allKnown := make([]Response, len(difficulties))
	for i, d := range difficulties {
		allKnown[i] = Response{Difficulty: d, Known: true}
	}
	theta, _, ok = Posterior(priorMean, priorSE, allKnown)
	if !ok {
		t.Fatalf("Posterior(all known) returned ok=false")
	}
	if theta <= priorMean {
		t.Errorf("all-known theta = %v, want above the prior (%v)", theta, priorMean)
	}
	if math.Abs(theta) > 20 {
		t.Errorf("all-known theta = %v, want a bounded estimate (|theta| <= 20), not a diverged/oscillated value", theta)
	}
}

func TestFalseAlarmRate(t *testing.T) {
	cases := []struct {
		name  string
		known []bool
		want  float64
	}{
		{"no pseudowords", nil, 0},
		{"none claimed known", []bool{false, false, false}, 0},
		{"all claimed known", []bool{true, true}, 1},
		{"half claimed known", []bool{true, false, true, false}, 0.5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FalseAlarmRate(tc.known); got != tc.want {
				t.Errorf("FalseAlarmRate(%v) = %v, want %v", tc.known, got, tc.want)
			}
		})
	}
}

func TestDifficultyAtProbability(t *testing.T) {
	theta := 5.0

	// At probability 0.5, the difficulty equal to theta itself should be returned.
	if got := DifficultyAtProbability(theta, 0.5); math.Abs(got-theta) > 1e-9 {
		t.Errorf("DifficultyAtProbability(theta, 0.5) = %v, want %v", got, theta)
	}

	// Higher confidence thresholds should require lower (easier) difficulty
	// -- i.e. the model is only "confident" (P>=0.95) about easier items.
	d95 := DifficultyAtProbability(theta, 0.95)
	if d95 >= theta {
		t.Errorf("DifficultyAtProbability(theta, 0.95) = %v, want < theta (%v)", d95, theta)
	}

	// Round-trip: ProbKnow at the returned difficulty should reproduce the
	// requested probability.
	for _, p := range []float64{0.5, 0.8, 0.95, 0.99} {
		d := DifficultyAtProbability(theta, p)
		if got := ProbKnow(theta, d); math.Abs(got-p) > 1e-9 {
			t.Errorf("ProbKnow(theta, DifficultyAtProbability(theta, %v)) = %v, want %v", p, got, p)
		}
	}
}
