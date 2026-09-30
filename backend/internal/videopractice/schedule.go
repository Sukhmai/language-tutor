package videopractice

import (
	"sort"
	"strings"
)

// Adaptive sets. Instead of a fixed item list planned when the set starts,
// the set practises a roster of words fixed at Begin: the new words the
// learner staged on the listen-first screen plus a few saved words from the
// excerpt for review. Each word climbs its ladder of item kinds; a miss
// drops it a rung and it comes back later, so the learner's last contact
// with a word is getting it right where possible. Items are created one at
// a time as the learner answers; see docs/video-practice-adaptive.md.

// Roster word roles and statuses (video_practice_set_words).
const (
	RoleNew    = "new"
	RoleReview = "review"

	WordActive     = "active"
	WordLearned    = "learned"
	WordUnfinished = "unfinished"
)

const (
	// MaxNewWords and MaxReviewWords cap the roster.
	MaxNewWords    = 4
	MaxReviewWords = 2
	// MaxWordCards caps word items per set; words still climbing when it is
	// reached are left unfinished for the review queue.
	MaxWordCards = 16
	// MaxMisses is how many misses a word gets before it is left unfinished.
	MaxMisses = 3
	// TailPosition is where an adaptive set's closing items (comprehension,
	// shadow) are stored, so word items created as the set goes (positions
	// 1, 2, ...) always come before them.
	TailPosition = 1000
	// masteredSkill is the skill probability at which a review word skips
	// the rungs that exercise it.
	masteredSkill = 0.6
	// retryWeight weights evidence from a card that re-asks a word the
	// learner just missed and saw the answer to.
	retryWeight = 0.5
)

// RetryWeight is the evidence weight of an item's answer: a retry shown
// right after the answer counts for less.
func RetryWeight(again bool) float64 {
	if again {
		return retryWeight
	}
	return 1
}

// RosterWord is one roster entry and its progress.
type RosterWord struct {
	UserWordID string
	Position   int32 // the word's token in the excerpt
	Role       string
	Ladder     []string
	StartRung  int
	Rung       int
	Misses     int
	// LastPosition is the item position the word was last asked at, -1
	// before its first item.
	LastPosition int32
	LastCorrect  bool
	Status       string
}

// Ladder is the kinds a word can climb in this excerpt, easiest first:
// pick its meaning, type its meaning in context, then recall it into its
// sentence. Recognition needs distractors and cloze a usable sentence, so
// either can be missing.
func Ladder(in PlanInput, w *PlanWord) []string {
	var out []string
	if in.Options != nil {
		if _, ok := in.Options(*w); ok {
			out = append(out, KindRecognition)
		}
	}
	out = append(out, KindMeaning)
	s := sentenceFor(in.Sentences, w.Position)
	if s.End > s.Start && len([]rune(w.Surface)) >= 2 {
		out = append(out, KindCloze)
	}
	return out
}

// eligible reports whether a content word can be practised at all.
func eligible(in PlanInput, w *PlanWord) bool {
	return w.Lexeme != "" && strings.TrimSpace(w.Translation) != "" && practicable(in, w)
}

// ReviewCandidates are the excerpt's saved words worth reviewing: not yet
// known, weakest first, one per lexeme, excluding the given positions.
func ReviewCandidates(in PlanInput, exclude map[int32]bool) []*PlanWord {
	seen := map[string]bool{}
	for i := range in.Words {
		if exclude[in.Words[i].Position] {
			seen[in.Words[i].Lexeme] = true
		}
	}
	var out []*PlanWord
	for i := range in.Words {
		w := &in.Words[i]
		if !w.Saved || w.UserWordID == "" || w.Status == "known" || seen[w.Lexeme] || !eligible(in, w) {
			continue
		}
		seen[w.Lexeme] = true
		out = append(out, w)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Mastery < out[j].Mastery })
	if len(out) > MaxReviewWords {
		out = out[:MaxReviewWords]
	}
	return out
}

// BuildRoster turns the learner's choices into roster words, in passage
// order. New words must have been saved already; positions that aren't a
// practicable saved content word of the excerpt are ignored, as are repeats
// of a lexeme.
func BuildRoster(in PlanInput, newPositions, reviewPositions []int32) []RosterWord {
	byPosition := map[int32]*PlanWord{}
	for i := range in.Words {
		byPosition[in.Words[i].Position] = &in.Words[i]
	}
	seen := map[string]bool{}
	var out []RosterWord
	add := func(positions []int32, role string, limit int) {
		count := 0
		for _, p := range positions {
			w := byPosition[p]
			if count == limit || w == nil || !w.Saved || w.UserWordID == "" || seen[w.Lexeme] || !eligible(in, w) {
				continue
			}
			seen[w.Lexeme] = true
			count++
			ladder := Ladder(in, w)
			start := 0
			if role == RoleReview {
				start = reviewStart(ladder, w)
			}
			out = append(out, RosterWord{UserWordID: w.UserWordID, Position: w.Position, Role: role, Ladder: ladder, StartRung: start, Rung: start, LastPosition: -1, Status: WordActive})
		}
	}
	add(newPositions, RoleNew, MaxNewWords)
	add(reviewPositions, RoleReview, MaxReviewWords)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Position < out[j].Position })
	return out
}

// reviewStart skips the rungs a saved word has already shown it can do,
// always leaving it at least its last rung.
func reviewStart(ladder []string, w *PlanWord) int {
	target := KindRecognition
	switch {
	case w.RecallMastery >= masteredSkill:
		target = KindCloze
	case w.RecognitionMastery >= masteredSkill:
		target = KindMeaning
	}
	for i, kind := range ladder {
		if kind == target {
			return i
		}
	}
	if target == KindRecognition {
		return 0
	}
	return len(ladder) - 1
}

// PickNext chooses the roster word to ask next, or -1 when none is active:
// words not asked yet first, then the one asked longest ago, so the roster
// is worked round-robin and a missed word comes back after the others.
func PickNext(roster []RosterWord) int {
	best := -1
	for i := range roster {
		if roster[i].Status != WordActive {
			continue
		}
		if best == -1 || roster[i].LastPosition < roster[best].LastPosition {
			best = i
		}
	}
	return best
}

// UseTaken reports whether a roster word has already been given the use
// rung; a set asks for one written sentence at most.
func UseTaken(roster []RosterWord) bool {
	for _, w := range roster {
		for _, kind := range w.Ladder {
			if kind == KindUse {
				return true
			}
		}
	}
	return false
}

// Record applies an answer to the word's current rung. A correct answer
// climbs a rung, and past the last one the word is learned — except that the
// first word to clear its ladder without a miss is stretched to writing a
// sentence with it, when useOpen. A miss drops a rung, and after MaxMisses
// the word is left unfinished. A use item is graded later, so answering it
// finishes the word either way.
func (w *RosterWord) Record(correct, useOpen bool) {
	w.LastCorrect = correct
	if w.Ladder[w.Rung] == KindUse {
		w.Status = WordLearned
		return
	}
	if correct {
		switch {
		case w.Rung < len(w.Ladder)-1:
			w.Rung++
		case useOpen && w.Misses == 0:
			w.Ladder = append(w.Ladder, KindUse)
			w.Rung++
		default:
			w.Status = WordLearned
		}
		return
	}
	w.Misses++
	if w.Misses >= MaxMisses {
		w.Status = WordUnfinished
		return
	}
	if w.Rung > 0 {
		w.Rung--
	}
}

// Again reports whether the word's next item re-asks it after a miss.
func (w *RosterWord) Again() bool {
	return w.LastPosition >= 0 && !w.LastCorrect
}

// WordItem builds the item for the word's current rung. Every word item in
// an adaptive set sits in the focus section; again marks a retry.
func WordItem(in PlanInput, w *RosterWord) (PlannedItem, bool) {
	var word *PlanWord
	for i := range in.Words {
		if in.Words[i].Position == w.Position {
			word = &in.Words[i]
			break
		}
	}
	if word == nil || w.Rung >= len(w.Ladder) {
		return PlannedItem{}, false
	}
	var item PlannedItem
	switch w.Ladder[w.Rung] {
	case KindRecognition:
		var options []string
		ok := false
		if in.Options != nil {
			options, ok = in.Options(*word)
		}
		if !ok {
			item = meaningItem(in, word)
		} else {
			item = recognitionItem(word, options)
		}
	case KindMeaning:
		item = meaningItem(in, word)
	case KindCloze:
		item = clozeItem(in, word)
	case KindUse:
		item = useItem(word)
	default:
		return PlannedItem{}, false
	}
	item.Prompt["section"] = SectionFocus
	item.Prompt["again"] = w.Again()
	return item, true
}

// Anchors are an adaptive set's line and question items: the dictation that
// opens it, and the comprehension questions and shadow line that close it.
func Anchors(in PlanInput) (head, tail []PlannedItem) {
	dictation, shadow := pickLines(in)
	head = []PlannedItem{dictationItem(in, dictation)}
	for range ComprehensionSlots {
		tail = append(tail, comprehensionSlot(in))
	}
	if shadow != nil {
		tail = append(tail, shadowItem(*shadow))
	}
	return head, tail
}
