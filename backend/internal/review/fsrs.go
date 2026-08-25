// Package review wraps go-fsrs so the rest of the backend never touches
// the library's own Card/Rating types directly, and holds the small pieces
// of domain logic (mastery scoring, status transitions, answer checking)
// that sit on top of it. See CLAUDE.md's text-analysis-pipeline notes for
// the broader schema this plugs into.
package review

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"time"

	gofsrs "github.com/open-spaced-repetition/go-fsrs/v3"
)

var scheduler = gofsrs.NewFSRS(gofsrs.DefaultParam())

// Grade is the FSRS rating a review maps to. Hard/Easy are never
// self-reported by the user (learners misuse self-rated difficulty) --
// instead they're assigned objectively by which exercise type succeeded:
// a recognition-mode (multiple-choice meaning check) pass is weaker
// evidence than a recall-mode (typed, cued-recall) pass, so it grades
// Hard instead of Good, producing a smaller stability gain.
type Grade int

const (
	GradeAgain Grade = iota
	GradeHard
	GradeGood
	GradeEasy
)

func (g Grade) rating() gofsrs.Rating {
	switch g {
	case GradeHard:
		return gofsrs.Hard
	case GradeGood:
		return gofsrs.Good
	case GradeEasy:
		return gofsrs.Easy
	default:
		return gofsrs.Again
	}
}

// Card is the subset of go-fsrs's Card that review_cards persists.
type Card struct {
	State         int16
	Stability     float64
	Difficulty    float64
	Reps          int32
	Lapses        int32
	ScheduledDays int32
	Due           time.Time // zero if never scheduled
	LastReview    time.Time // zero if never reviewed
	// FuzzSeed is a stable card identity used to make interval fuzzing
	// repeatable across retries without persisting another scheduling field.
	FuzzSeed string
}

func (c Card) toFSRS() gofsrs.Card {
	card := gofsrs.NewCard()
	card.State = gofsrs.State(c.State)
	card.Stability = c.Stability
	card.Difficulty = c.Difficulty
	card.Reps = uint64(c.Reps)
	card.Lapses = uint64(c.Lapses)
	card.ScheduledDays = uint64(c.ScheduledDays)
	card.Due = c.Due
	card.LastReview = c.LastReview
	return card
}

// Schedule grades a card and returns the updated FSRS state to persist.
func Schedule(card Card, grade Grade, now time.Time) Card {
	next := scheduler.Next(card.toFSRS(), now, grade.rating()).Card
	next = fuzzReviewInterval(next, card, grade, now)
	return Card{
		State:         int16(next.State),
		Stability:     next.Stability,
		Difficulty:    next.Difficulty,
		Reps:          int32(next.Reps),
		Lapses:        int32(next.Lapses),
		ScheduledDays: int32(next.ScheduledDays),
		Due:           next.Due,
		LastReview:    next.LastReview,
		FuzzSeed:      card.FuzzSeed,
	}
}

const (
	// Anki does not fuzz very short intervals. Keep learning/relearning
	// delays exact and only spread proper review intervals of three days or
	// longer.
	minimumFuzzIntervalDays = uint64(3)
	fuzzFraction            = 0.05
)

// fuzzReviewInterval applies the small interval spread used by Anki to
// review cards. FSRS remains responsible for the un-fuzzed interval; this
// only changes the day on which otherwise synchronized review cards return.
// The seed includes the card identity and scheduling event so a retried
// submission produces the same due date.
func fuzzReviewInterval(next gofsrs.Card, current Card, grade Grade, now time.Time) gofsrs.Card {
	if next.State != gofsrs.Review || next.ScheduledDays < minimumFuzzIntervalDays {
		return next
	}

	interval := next.ScheduledDays
	minimum := uint64(math.Max(2, math.Round(float64(interval)*(1-fuzzFraction)-1)))
	maximum := uint64(math.Round(float64(interval)*(1+fuzzFraction) + 1))

	// Do not let fuzz make a successful review shorter than the interval that
	// was already scheduled, matching Anki's guard against interval regressions.
	if interval > uint64(current.ScheduledDays) && current.ScheduledDays > 0 {
		minimum = maxUint64(minimum, uint64(current.ScheduledDays)+1)
	}
	if minimum > maximum {
		minimum = maximum
	}

	span := maximum - minimum + 1
	unit := deterministicFuzzUnit(current, grade, interval)
	fuzzed := minimum + uint64(unit*float64(span))
	if fuzzed > maximum { // defensive guard for floating-point rounding
		fuzzed = maximum
	}

	next.ScheduledDays = fuzzed
	next.Due = now.Add(time.Duration(fuzzed) * 24 * time.Hour)
	return next
}

func deterministicFuzzUnit(card Card, grade Grade, interval uint64) float64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(card.FuzzSeed))
	var buf [8]byte
	for _, value := range []uint64{
		interval,
		uint64(card.ScheduledDays),
		uint64(card.Reps),
		uint64(card.Lapses),
		uint64(grade),
		uint64(card.Due.UnixNano()),
		uint64(card.LastReview.UnixNano()),
	} {
		binary.LittleEndian.PutUint64(buf[:], value)
		_, _ = h.Write(buf[:])
	}
	// Modulo keeps the result strictly below 1, which makes the integer range
	// calculation above inclusive without an out-of-range edge case.
	return float64(h.Sum64()%1_000_000) / 1_000_000
}

func maxUint64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}
