// Package irt fits a 1-parameter-logistic (Rasch) item-response model to
// vocab-probe responses, replacing the old binary-search rank estimate
// with a proper ability estimate + confidence interval. Difficulty and
// ability share one scale: log(rank) for real words, and an
// equivalent-band value for pseudowords (see
// analyzer/scripts/build_pseudoword_dict.py) -- so "knowing" a word at
// difficulty d means P(know) = 0.5 when theta == d.
//
// Deliberately dependency-light (stdlib math only): the MLE fit is a
// handful of Newton-Raphson iterations, not a call into a stats library.
package irt

import "math"

// Response is one item response on the shared log(rank) difficulty scale.
type Response struct {
	Difficulty float64
	Known      bool
}

const (
	// bisectionBound is generous relative to any realistic difficulty
	// (log(rank) tops out around log(20000) =~ 9.9): wide enough that the
	// true MLE root is never at the boundary for real data, while staying
	// well clear of exp() overflow.
	bisectionBound      = 50.0
	bisectionIterations = 60

	// maxNewtonStep damps Posterior's Newton-Raphson iteration. Far from the
	// optimum -- e.g. a batch whose real-word responses are almost all
	// "known" or almost all "unknown" relative to the prior, which pushes
	// every item's P(know) toward 0 or 1 and collapses the Hessian toward
	// just the prior's curvature -- an unclamped step can wildly overshoot,
	// landing somewhere that flips every item's P(know) the other way and
	// overshoots back, oscillating rather than converging (the same
	// steep-likelihood failure mode documented on scoreAt below, which is
	// why FitTheta uses bisection instead). Clamping the per-iteration step
	// turns that into ordinary damped Newton-Raphson: still concave, still
	// converges to the same MAP estimate, just possibly over more of the 25
	// iterations when the prior and evidence disagree sharply.
	maxNewtonStep = 4.0
)

// Posterior updates a normal ability prior with a batch of Rasch responses.
// The Laplace approximation is deterministic, dependency-free, and keeps a
// repeat probe from discarding the evidence accumulated by earlier sessions.
func Posterior(priorMean, priorSE float64, responses []Response) (mean, se float64, ok bool) {
	if len(responses) == 0 || priorSE <= 0 {
		return 0, 0, false
	}
	priorVariance := priorSE * priorSE
	theta := priorMean
	for range 25 {
		gradient := -(theta - priorMean) / priorVariance
		hessian := -1 / priorVariance
		for _, r := range responses {
			p := ProbKnow(theta, r.Difficulty)
			y := 0.0
			if r.Known {
				y = 1
			}
			gradient += y - p
			hessian -= p * (1 - p)
		}
		step := gradient / hessian
		step = math.Max(-maxNewtonStep, math.Min(maxNewtonStep, step))
		theta -= step
		if math.Abs(step) < 1e-8 {
			break
		}
	}
	information := 1 / priorVariance
	for _, r := range responses {
		p := ProbKnow(theta, r.Difficulty)
		information += p * (1 - p)
	}
	if information <= 0 {
		return 0, 0, false
	}
	return theta, 1 / math.Sqrt(information), true
}

// ProbKnow is the Rasch model: P(know) = sigmoid(theta - difficulty).
func ProbKnow(theta, difficulty float64) float64 {
	return 1 / (1 + math.Exp(-(theta - difficulty)))
}

// scoreAt is the log-likelihood derivative w.r.t. theta at a given theta:
// sum(observed - P(know)). It's monotonically non-increasing in theta
// (increasing theta only ever increases every P(know) term), so its root
// -- the MLE -- can be found by bisection rather than Newton-Raphson,
// which this model's very steep likelihood surface (well-separated
// difficulty/response data) can send oscillating off to +/-infinity with
// unclamped steps.
func scoreAt(theta float64, responses []Response) float64 {
	var score float64
	for _, r := range responses {
		p := ProbKnow(theta, r.Difficulty)
		observed := 0.0
		if r.Known {
			observed = 1.0
		}
		score += observed - p
	}
	return score
}

// FitTheta estimates ability theta via bisection MLE on the Rasch model,
// using only real-word responses (pseudoword responses should be scored
// separately with FalseAlarmRate, not folded into this fit -- an
// overclaimed pseudoword shouldn't drag theta up the same way a correct
// real-word answer does). se is the standard error from the inverse
// Fisher information at the fitted theta.
//
// ok is false when the MLE is degenerate: no responses, or every response
// the same (all-known or all-unknown), which drives theta to +/-infinity
// under this model. Callers should treat that as "need more/wider-range
// data" rather than trust an unbounded estimate.
func FitTheta(responses []Response) (theta, se float64, ok bool) {
	if len(responses) == 0 {
		return 0, 0, false
	}

	allKnown, allUnknown := true, true
	for _, r := range responses {
		if r.Known {
			allUnknown = false
		} else {
			allKnown = false
		}
	}
	if allKnown || allUnknown {
		return 0, 0, false
	}

	lo, hi := -bisectionBound, bisectionBound
	for range bisectionIterations {
		mid := (lo + hi) / 2
		if scoreAt(mid, responses) > 0 {
			lo = mid
		} else {
			hi = mid
		}
	}
	theta = (lo + hi) / 2

	var info float64
	for _, r := range responses {
		p := ProbKnow(theta, r.Difficulty)
		info += p * (1 - p)
	}
	if info <= 0 {
		return 0, 0, false
	}

	return theta, 1 / math.Sqrt(info), true
}

// FalseAlarmRate is the fraction of pseudoword items a user claimed to
// know -- the direct overclaiming signal a Yes/No vocabulary test relies
// on. known[i] is true when the user self-reported knowing pseudoword i.
func FalseAlarmRate(known []bool) float64 {
	if len(known) == 0 {
		return 0
	}
	var falseAlarms int
	for _, k := range known {
		if k {
			falseAlarms++
		}
	}
	return float64(falseAlarms) / float64(len(known))
}

// DifficultyAtProbability inverts the Rasch curve: the difficulty at
// which P(know) == probability, given ability theta. Used to find the
// rank below which the model is confident enough (e.g. probability=0.95,
// evaluated at theta's lower confidence bound rather than the point
// estimate) to treat as fully known outright -- see
// vocab.ComputeSeedZone's LowerBoundRank.
//
// probability must be in (0, 1) exclusive; returns +/-Inf at the bounds
// since the logit is unbounded there.
func DifficultyAtProbability(theta, probability float64) float64 {
	logit := math.Log(probability / (1 - probability))
	return theta - logit
}
