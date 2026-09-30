package videopractice

import (
	"strings"
	"testing"
)

func fixture(n int, audio bool) (string, []Sentence, []Token) {
	var body strings.Builder
	sentences := make([]Sentence, 0, n)
	tokens := make([]Token, 0, n*10)
	for i := 0; i < n; i++ {
		start := int32(len([]rune(body.String())))
		line := "Casa bonita aparece. "
		body.WriteString(line)
		end := int32(len([]rune(body.String())))
		sentences = append(sentences, Sentence{Start: start, End: end, TokenStart: int32(i * 10), TokenEnd: int32(i*10 + 9), Text: line, Translation: "A pretty house appears."})
		for j := 0; j < 10; j++ {
			tokens = append(tokens, Token{Position: int32(i*10 + j), POS: "NOUN", Rank: 1000, Timed: audio, StartMS: i*5000 + j*400, EndMS: i*5000 + j*400 + 350})
		}
	}
	return body.String(), sentences, tokens
}
func TestChooseExcerptsDistinctAndScored(t *testing.T) {
	body, sents, tokens := fixture(36, true)
	for i := 0; i < 6; i++ {
		tokens[i].Saved = true
	}
	all := Candidates(body, sents, tokens, 1200)
	if len(all) == 0 {
		t.Fatal("no candidates")
	}
	chosen := ChooseExcerpts(all, nil, ExcerptCount(TextDuration(tokens)))
	if len(chosen) != 3 {
		t.Fatalf("got %d excerpts", len(chosen))
	}
	if chosen[0].TokenStart != 0 {
		t.Fatalf("saved-word clip at the start was not chosen: %+v", chosen)
	}
	for i, a := range chosen {
		if !a.HasAudio || a.TokenEnd <= a.TokenStart {
			t.Fatalf("invalid audio clip: %+v", a)
		}
		if i > 0 && chosen[i-1].TokenStart >= a.TokenStart {
			t.Fatalf("not in video order: %+v", chosen)
		}
		for j, b := range chosen {
			if i != j && overlaps(a, b) {
				t.Fatalf("overlap %d %d", i, j)
			}
		}
	}
}

func TestExcerptCountScalesWithLength(t *testing.T) {
	for _, tc := range []struct {
		seconds float64
		want    int
	}{{0, 3}, {60, 3}, {179, 3}, {540, 3}, {720, 4}, {1200, 7}, {2400, 12}, {9000, 12}} {
		if got := ExcerptCount(tc.seconds); got != tc.want {
			t.Errorf("ExcerptCount(%v) = %d, want %d", tc.seconds, got, tc.want)
		}
	}
}

func TestChooseExcerptsSpreadsAcrossALongVideo(t *testing.T) {
	body, sents, tokens := fixture(240, true) // 20 minutes
	want := ExcerptCount(TextDuration(tokens))
	if want != 7 {
		t.Fatalf("fixture count = %d, want 7", want)
	}
	chosen := ChooseExcerpts(Candidates(body, sents, tokens, 0), nil, want)
	if len(chosen) != want {
		t.Fatalf("got %d excerpts, want %d", len(chosen), want)
	}
	for i := 1; i < len(chosen); i++ {
		if d := chosen[i].StartMS - chosen[i-1].StartMS; d < 45000 {
			t.Fatalf("excerpts %d and %d only %dms apart", i-1, i, d)
		}
	}
}

func TestChooseExcerptsKeepsPinnedRanges(t *testing.T) {
	body, sents, tokens := fixture(240, true)
	all := Candidates(body, sents, tokens, 0)
	// A practised range that is no longer a candidate, and an older set that
	// overlaps a newer one on the same passage.
	pinned := []Candidate{
		{TokenStart: 1000, TokenEnd: 1030, StartMS: 500000, EndMS: 515000, HasAudio: true, Text: "old"},
		{TokenStart: 1010, TokenEnd: 1040, StartMS: 502000, EndMS: 517000, HasAudio: true, Text: "older duplicate"},
	}
	chosen := ChooseExcerpts(all, pinned, 7)
	if len(chosen) != 7 {
		t.Fatalf("got %d excerpts, want 7 including the pinned one", len(chosen))
	}
	kept := 0
	for i, c := range chosen {
		if c.Text == "older duplicate" {
			t.Fatal("older set on the same passage was kept")
		}
		if c.Text == "old" {
			kept++
		}
		for j, o := range chosen {
			if i != j && overlaps(c, o) {
				t.Fatalf("overlap %d %d", i, j)
			}
		}
	}
	if kept != 1 {
		t.Fatalf("pinned range kept %d times", kept)
	}
	again := ChooseExcerpts(all, pinned, 7)
	for i := range chosen {
		if chosen[i] != again[i] {
			t.Fatal("selection is not deterministic")
		}
	}
	// More pinned ranges than the target are all kept and nothing is added.
	if got := ChooseExcerpts(all, pinned, 1); len(got) != 1 || got[0].Text != "old" {
		t.Fatalf("pinned beyond target: %+v", got)
	}
}

func TestTextFallbackAndSparseTiming(t *testing.T) {
	body, sents, tokens := fixture(8, false)
	all := Candidates(body, sents, tokens, 0)
	if len(all) == 0 || all[0].HasAudio {
		t.Fatal("text fallback unavailable")
	}
	for i := range tokens {
		tokens[i].Timed = i%3 == 0
	}
	all = Candidates(body, sents, tokens, 0)
	if len(all) == 0 || all[0].HasAudio {
		t.Fatal("sparse timing treated as audio")
	}
}
func TestShortAndUnfamiliar(t *testing.T) {
	body, sents, tokens := fixture(5, true)
	if got := ChooseExcerpts(Candidates(body, sents, tokens, 0), nil, ExcerptCount(TextDuration(tokens))); len(got) != 1 {
		t.Fatalf("short video: %d", len(got))
	}
	for i := range tokens {
		tokens[i].Rank = 9000
	}
	if got := Candidates(body, sents, tokens, 1000); len(got) != 0 {
		t.Fatalf("unfamiliar clip accepted: %d", len(got))
	}
}
func TestParagraphBoundary(t *testing.T) {
	body, sents, tokens := fixture(8, false)
	cut := int(sents[4].Start)
	body = body[:cut] + "\n\n" + body[cut:]
	for i := 4; i < len(sents); i++ {
		sents[i].Start += 2
		sents[i].End += 2
	}
	for _, c := range Candidates(body, sents, tokens, 0) {
		if strings.Contains(c.Text, "\n\n") {
			t.Fatalf("crossed paragraph: %q", c.Text)
		}
	}
}

func TestOverlappingSentenceOffsets(t *testing.T) {
	body, sents, tokens := fixture(8, false)
	// A later sentence starts before the previous one ends, as can happen
	// with overlapping sentence spans in stored translation data.
	sents[4].Start = sents[3].End - 28
	got := Candidates(body, sents, tokens, 0)
	if len(got) == 0 {
		t.Fatal("expected candidates on either side of the overlap")
	}
	for _, c := range got {
		if c.TokenStart <= sents[3].TokenEnd && c.TokenEnd >= sents[4].TokenStart {
			t.Fatalf("candidate crossed overlapping sentence boundary: %+v", c)
		}
	}
}
