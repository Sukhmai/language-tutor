package videopractice

import (
	"fmt"
	"testing"
)

// rosterFixture saves every word of planFixture, with composite mastery
// rising by position.
func rosterFixture(sentences int) PlanInput {
	in := planFixture(sentences, true)
	for i := range in.Words {
		in.Words[i].Saved = true
		in.Words[i].UserWordID = fmt.Sprintf("uw-%d", in.Words[i].Position)
		in.Words[i].Mastery = float64(i) / 100
	}
	return in
}

// run answers the roster until no word is active or cap cards were asked,
// using answer(word, rung kind) for each verdict, and returns the kinds asked
// per word.
func run(roster []RosterWord, cap int, answer func(RosterWord) bool) map[string][]string {
	asked := map[string][]string{}
	for position := int32(1); int(position) <= cap; position++ {
		i := PickNext(roster)
		if i < 0 {
			break
		}
		w := &roster[i]
		asked[w.UserWordID] = append(asked[w.UserWordID], w.Ladder[w.Rung])
		w.LastPosition = position
		w.Record(answer(*w), !UseTaken(roster))
	}
	return asked
}

func TestBuildRosterKeepsChosenWords(t *testing.T) {
	in := rosterFixture(3)
	in.Words[5].Saved, in.Words[5].UserWordID = false, "" // staging failed to save
	roster := BuildRoster(in, []int32{9, 1, 5, 2, 3, 4}, []int32{7, 1})
	var got []string
	for _, w := range roster {
		got = append(got, fmt.Sprintf("%d:%s", w.Position, w.Role))
	}
	// Passage order; unsaved 5 dropped; new capped at four; review 1 is
	// already a new word.
	want := "[1:new 2:new 3:new 7:review 9:new]"
	if fmt.Sprint(got) != want {
		t.Fatalf("roster = %v, want %s", got, want)
	}
}

func TestLadderDropsUnavailableKinds(t *testing.T) {
	in := rosterFixture(1)
	if got := fmt.Sprint(Ladder(in, &in.Words[0])); got != "[recognition meaning cloze]" {
		t.Fatalf("ladder = %s", got)
	}
	in.Options = func(PlanWord) ([]string, bool) { return nil, false }
	in.Words[1].Surface = "a"
	if got := fmt.Sprint(Ladder(in, &in.Words[1])); got != "[meaning]" {
		t.Fatalf("ladder without distractors or a clozable surface = %s", got)
	}
}

func TestReviewStartSkipsMasteredSkills(t *testing.T) {
	in := rosterFixture(1)
	in.Words[0].RecognitionMastery = 0.8
	in.Words[1].RecallMastery = 0.7
	roster := BuildRoster(in, nil, []int32{0, 1})
	if roster[0].Ladder[roster[0].StartRung] != KindMeaning {
		t.Fatalf("strong recognition should start at meaning, got %s", roster[0].Ladder[roster[0].StartRung])
	}
	if roster[1].Ladder[roster[1].StartRung] != KindCloze {
		t.Fatalf("strong recall should start at cloze, got %s", roster[1].Ladder[roster[1].StartRung])
	}
}

func TestReviewCandidatesWeakestFirst(t *testing.T) {
	in := rosterFixture(2)
	in.Words[0].Status = "known"
	in.Words[3].Mastery = -1
	got := ReviewCandidates(in, map[int32]bool{1: true})
	if len(got) != MaxReviewWords || got[0].Position != 3 || got[1].Position != 2 {
		t.Fatalf("candidates = %v", got)
	}
}

func TestAllCorrectClimbsRoundRobin(t *testing.T) {
	in := rosterFixture(1)
	roster := BuildRoster(in, []int32{0, 1, 2}, nil)
	asked := run(roster, MaxWordCards, func(RosterWord) bool { return true })
	// The first word to clear cleanly is stretched to a written sentence;
	// the others finish at cloze.
	if got := fmt.Sprint(asked["uw-0"]); got != "[recognition meaning cloze use]" {
		t.Fatalf("first word asked %s", got)
	}
	if got := fmt.Sprint(asked["uw-1"]); got != "[recognition meaning cloze]" {
		t.Fatalf("second word asked %s", got)
	}
	for _, w := range roster {
		if w.Status != WordLearned {
			t.Fatalf("word %s ended %s", w.UserWordID, w.Status)
		}
	}
}

func TestMissDropsARungAndComesBackLater(t *testing.T) {
	in := rosterFixture(1)
	roster := BuildRoster(in, []int32{0, 1, 2}, nil)
	missed := false
	var order []string
	for position := int32(1); position <= 8; position++ {
		i := PickNext(roster)
		w := &roster[i]
		order = append(order, w.UserWordID)
		w.LastPosition = position
		// Miss the first word's meaning card once.
		correct := !(w.UserWordID == "uw-0" && w.Ladder[w.Rung] == KindMeaning && !missed)
		if !correct {
			missed = true
		}
		w.Record(correct, !UseTaken(roster))
		if !correct {
			if w.Ladder[w.Rung] != KindRecognition {
				t.Fatalf("miss should drop to recognition, at %s", w.Ladder[w.Rung])
			}
			if !w.Again() {
				t.Fatal("retry should be marked again")
			}
		}
	}
	// uw-0 missed at position 4; the other two words come before it again.
	if fmt.Sprint(order[3:7]) != "[uw-0 uw-1 uw-2 uw-0]" {
		t.Fatalf("order = %v", order)
	}
	if UseTaken(roster) && roster[0].Ladder[len(roster[0].Ladder)-1] == KindUse {
		t.Fatal("a word with a miss must not be stretched to use")
	}
}

func TestRepeatedMissesLeaveWordUnfinished(t *testing.T) {
	in := rosterFixture(1)
	roster := BuildRoster(in, []int32{0}, nil)
	asked := run(roster, MaxWordCards, func(RosterWord) bool { return false })
	if len(asked["uw-0"]) != MaxMisses || roster[0].Status != WordUnfinished {
		t.Fatalf("asked %v, status %s", asked["uw-0"], roster[0].Status)
	}
}

func TestWordItemMarksRetryAndSection(t *testing.T) {
	in := rosterFixture(1)
	roster := BuildRoster(in, []int32{2}, nil)
	w := &roster[0]
	item, ok := WordItem(in, w)
	if !ok || item.Kind != KindRecognition || item.Prompt["section"] != SectionFocus || item.Prompt["again"] != false {
		t.Fatalf("first item = %+v", item)
	}
	w.LastPosition = 1
	w.Record(false, true)
	item, _ = WordItem(in, w)
	if item.Prompt["again"] != true {
		t.Fatal("item after a miss should be marked again")
	}
}

func TestAnchors(t *testing.T) {
	head, tail := Anchors(planFixture(2, true))
	if kinds(head) != "dictation" || kinds(tail) != "comprehension,comprehension,shadow" {
		t.Fatalf("anchors = %s | %s", kinds(head), kinds(tail))
	}
	_, tail = Anchors(planFixture(2, false))
	if kinds(tail) != "comprehension,comprehension" {
		t.Fatalf("no-audio tail = %s", kinds(tail))
	}
}
