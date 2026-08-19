package vocab

import "testing"

// The passage from the practice design's reference screen, so the expected
// windows below are the ones the UI was drawn against.
const passageText = "La casa de mis abuelos olía a sal y a madera vieja. " +
	"Cuando era niño iba a la playa todos los veranos, y volvíamos con los bolsillos llenos de conchas. " +
	"Nadie nos esperaba con prisa."

// offsets of "iba" within passageText, in codepoints
func target(t *testing.T, content, surface string) (int32, int32) {
	t.Helper()
	runes := []rune(content)
	want := []rune(surface)
	for i := 0; i+len(want) <= len(runes); i++ {
		if string(runes[i:i+len(want)]) == surface {
			return int32(i), int32(i + len(want))
		}
	}
	t.Fatalf("surface %q not found in content", surface)
	return 0, 0
}

func TestSentenceBoundsMatchesSnippet(t *testing.T) {
	start, end := target(t, passageText, "iba")
	sentStart, sentEnd := SentenceBounds(passageText, start, end)

	snippet, _, _ := ExtractSnippetWithOffsets(passageText, start, end)
	if got := string([]rune(passageText)[sentStart:sentEnd]); got != snippet {
		t.Errorf("bounds do not select the snippet:\n got %q\nwant %q", got, snippet)
	}
}

func TestExtractPassageWidensBothWays(t *testing.T) {
	start, end := target(t, passageText, "iba")
	sentStart, sentEnd := SentenceBounds(passageText, start, end)

	leadIn, leadOut, passageStart, passageEnd := ExtractPassage(passageText, sentStart, sentEnd,
		PassageOptions{SentencesBefore: 1, SentencesAfter: 2, MaxRunes: 450, Answer: "iba"})

	// The whitespace between a lead and the target sentence is kept: the
	// client renders them as adjacent text nodes, and trimming it here would
	// paint "vieja.Cuando".
	if want := "La casa de mis abuelos olía a sal y a madera vieja. "; leadIn != want {
		t.Errorf("leadIn = %q, want %q", leadIn, want)
	}
	if want := " Nadie nos esperaba con prisa."; leadOut != want {
		t.Errorf("leadOut = %q, want %q", leadOut, want)
	}
	// The bounds must select exactly leadIn + <target sentence> + leadOut.
	runes := []rune(passageText)
	if got, want := string(runes[passageStart:sentStart]), leadIn; got != want {
		t.Errorf("passageStart selects %q, want %q", got, want)
	}
	if got, want := string(runes[sentEnd:passageEnd]), leadOut; got != want {
		t.Errorf("passageEnd selects %q, want %q", got, want)
	}
}

func TestExtractPassageDropsSentencesRepeatingTheAnswer(t *testing.T) {
	// "vieja" appears in the lead-in sentence; showing it would hand over
	// the answer the blank is asking for.
	content := "Era una casa vieja. Vivíamos en la casa vieja de mis abuelos. Nadie nos esperaba."
	// The second occurrence -- the one in the middle sentence.
	start, _ := target(t, content, "vieja de")
	end := start + int32(len([]rune("vieja")))
	sentStart, sentEnd := SentenceBounds(content, start, end)

	leadIn, leadOut, _, _ := ExtractPassage(content, sentStart, sentEnd,
		PassageOptions{SentencesBefore: 1, SentencesAfter: 1, MaxRunes: 450, Answer: "vieja"})

	if leadIn != "" {
		t.Errorf("leadIn = %q, want it dropped for repeating the answer", leadIn)
	}
	if want := " Nadie nos esperaba."; leadOut != want {
		t.Errorf("leadOut = %q, want %q", leadOut, want)
	}
}

func TestExtractPassageRespectsRuneCap(t *testing.T) {
	start, end := target(t, passageText, "iba")
	sentStart, sentEnd := SentenceBounds(passageText, start, end)

	// A cap barely above the target sentence leaves no room to widen.
	leadIn, leadOut, passageStart, passageEnd := ExtractPassage(passageText, sentStart, sentEnd,
		PassageOptions{SentencesBefore: 1, SentencesAfter: 2, MaxRunes: int(sentEnd-sentStart) + 5})

	if leadIn != "" || leadOut != "" {
		t.Errorf("expected no widening under a tight cap, got leadIn=%q leadOut=%q", leadIn, leadOut)
	}
	if passageStart != sentStart || passageEnd != sentEnd {
		t.Errorf("bounds = [%d,%d), want [%d,%d)", passageStart, passageEnd, sentStart, sentEnd)
	}
}

func TestExtractPassageAtTextEdges(t *testing.T) {
	content := "Solo una frase."
	sentStart, sentEnd := SentenceBounds(content, 5, 8)

	leadIn, leadOut, passageStart, passageEnd := ExtractPassage(content, sentStart, sentEnd,
		PassageOptions{SentencesBefore: 2, SentencesAfter: 2, MaxRunes: 450})

	if leadIn != "" || leadOut != "" {
		t.Errorf("single-sentence text should have no lead, got %q / %q", leadIn, leadOut)
	}
	if passageStart != sentStart || passageEnd != sentEnd {
		t.Errorf("bounds = [%d,%d), want [%d,%d)", passageStart, passageEnd, sentStart, sentEnd)
	}
}

func TestExtractPassageCrossesParagraphBreak(t *testing.T) {
	content := "Primera línea.\n\nSegunda línea aquí.\n\nTercera línea."
	sentStart, sentEnd := SentenceBounds(content, 16, 23) // inside "Segunda"

	leadIn, leadOut, _, _ := ExtractPassage(content, sentStart, sentEnd,
		PassageOptions{SentencesBefore: 1, SentencesAfter: 1, MaxRunes: 450})

	if want := "Primera línea.\n\n"; leadIn != want {
		t.Errorf("leadIn = %q, want %q", leadIn, want)
	}
	if want := "\n\nTercera línea."; leadOut != want {
		t.Errorf("leadOut = %q, want %q", leadOut, want)
	}
}

func TestContainsWordIsBoundedAndCaseInsensitive(t *testing.T) {
	cases := []struct {
		text, word string
		want       bool
	}{
		{"Cuando era niño iba a la playa", "iba", true},
		{"Cuando era niño iba, a la playa", "iba", true},
		{"Iba a la playa", "iba", true},
		{"La comida estaba tibia", "iba", false}, // substring, not a word
		{"libatorio", "iba", false},
		{"", "iba", false},
		{"cualquier cosa", "", false},
	}
	for _, c := range cases {
		if got := containsWord(c.text, c.word); got != c.want {
			t.Errorf("containsWord(%q, %q) = %v, want %v", c.text, c.word, got, c.want)
		}
	}
}
