// Package review wraps go-fsrs so the rest of the backend never touches
// the library's own Card/Rating types directly, and holds the small pieces
// of domain logic (mastery scoring, status transitions, answer checking)
// that sit on top of it. See CLAUDE.md's text-analysis-pipeline notes for
// the broader schema this plugs into.
package review

import (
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
	return Card{
		State:         int16(next.State),
		Stability:     next.Stability,
		Difficulty:    next.Difficulty,
		Reps:          int32(next.Reps),
		Lapses:        int32(next.Lapses),
		ScheduledDays: int32(next.ScheduledDays),
		Due:           next.Due,
		LastReview:    next.LastReview,
	}
}
