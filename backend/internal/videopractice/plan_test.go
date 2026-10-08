package videopractice

import (
	"fmt"
	"strings"
	"testing"
)

// planFixture builds sentences of four content words each ("Word0 word1 ...").
func planFixture(sentenceCount int, audio bool) PlanInput {
	var body strings.Builder
	var sentences []Sentence
	var words []PlanWord
	position := int32(0)
	for range sentenceCount {
		start := int32(len([]rune(body.String())))
		firstToken := position
		for w := range 4 {
			if w > 0 {
				body.WriteString(" ")
			}
			surface := fmt.Sprintf("palabra%c", 'a'+rune(position))
			wordStart := int32(len([]rune(body.String())))
			body.WriteString(surface)
			pos := "NOUN"
			if w == 0 {
				pos = "VERB"
			}
			words = append(words, PlanWord{
				Position: position, Start: wordStart, End: wordStart + int32(len(surface)),
				Surface: surface, Lemma: surface, Translation: fmt.Sprintf("word %d", position),
				POS: pos, Lexeme: fmt.Sprintf("lex-%d", position),
			})
			position++
		}
		body.WriteString(". ")
		end := int32(len([]rune(body.String())))
		sentences = append(sentences, Sentence{Start: start, End: end - 1, TokenStart: firstToken, TokenEnd: position - 1, Text: strings.TrimSpace(body.String()[start:end])})
	}
	return PlanInput{
		Body:      body.String(),
		Excerpt:   Candidate{TokenStart: 0, TokenEnd: position - 1, Text: body.String(), HasAudio: audio},
		Sentences: sentences,
		Words:     words,
		Options: func(w PlanWord) ([]string, bool) {
			return []string{"decoy a", w.Translation, "decoy b", "decoy c"}, true
		},
	}
}

func kinds(items []PlannedItem) string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.Kind
	}
	return strings.Join(out, ",")
}

func TestClozeSplitsSentence(t *testing.T) {
	in := rosterFixture(3)
	for _, w := range BuildRoster(in, []int32{1, 5, 9}, nil) {
		w.Rung = len(w.Ladder) - 1 // cloze
		item, ok := WordItem(in, &w)
		if !ok || item.Kind != KindCloze {
			t.Fatalf("rung %d gave %+v", w.Rung, item)
		}
		surface := item.Answer["text"].(string)
		sentence := sentenceFor(in.Sentences, item.Word.Position)
		rebuilt := strings.TrimSpace(fmt.Sprintf("%s %s %s", item.Prompt["before"], surface, item.Prompt["after"]))
		if strings.Join(strings.Fields(rebuilt), " ") != strings.TrimSuffix(sentence.Text, ".") && strings.Join(strings.Fields(rebuilt), " ") != sentence.Text {
			t.Fatalf("cloze %q / %q / %q does not rebuild %q", item.Prompt["before"], surface, item.Prompt["after"], sentence.Text)
		}
		if strings.Contains(fmt.Sprint(item.Prompt), surface) {
			t.Fatalf("cloze prompt leaks its answer %q", surface)
		}
	}
}

func TestAnchorsDictationWithoutAudio(t *testing.T) {
	head, _ := Anchors(planFixture(1, false))
	if head[0].Prompt["has_audio"] != false {
		t.Fatal("dictation without audio must be a recall line")
	}
}

func TestAnchorsShadowAndDictationUseDifferentLines(t *testing.T) {
	in := planFixture(2, true)
	in.Sentences[1].Text = "Corta." // shortest -> shadow
	head, tail := Anchors(in)
	last := tail[len(tail)-1]
	if last.Kind != KindShadow || last.Prompt["text"] != "Corta." {
		t.Fatalf("shadow = %+v", last)
	}
	if head[0].Answer["text"] == "Corta." {
		t.Fatal("dictation repeated the shadow line")
	}
}

func TestRosterSkipsNumbersAndProperNouns(t *testing.T) {
	body := "Pesaron la comida en París en 1992."
	word := func(position int32, surface, pos string) PlanWord {
		start := int32(len([]rune(body[:strings.Index(body, surface)])))
		return PlanWord{Position: position, Start: start, End: start + int32(len([]rune(surface))), Surface: surface, Lemma: strings.ToLower(surface), Translation: "x " + surface, POS: pos, Lexeme: "lex-" + surface, Saved: true, UserWordID: "uw-" + surface}
	}
	in := PlanInput{
		Body:      body,
		Excerpt:   Candidate{TokenStart: 0, TokenEnd: 7, Text: body},
		Sentences: []Sentence{{Start: 0, End: int32(len([]rune(body))), TokenStart: 0, TokenEnd: 7, Text: body}},
		Words:     []PlanWord{word(0, "Pesaron", "VERB"), word(2, "comida", "NOUN"), word(4, "París", "VERB"), word(6, "1992", "NOUN")},
	}
	var got []int32
	for _, w := range BuildRoster(in, []int32{0, 2, 4, 6}, nil) {
		got = append(got, w.Position)
	}
	// A sentence-initial capital stays eligible.
	if fmt.Sprint(got) != "[0 2]" {
		t.Fatalf("roster positions = %v", got)
	}
}

func TestDictationSplitsLongSentenceAtClauses(t *testing.T) {
	body := "En otro de mis vídeos ya habíamos hablado del input, que prácticamente es escuchar, recibir, como ser el receptor de toda la información, de toda esta lengua, de todos estos modismos, frases, como estructuras para que tú puedas formar tus propias ideas, tus propias opiniones, tus propias frases con la estructura que estás recibiendo."
	var tokens []PlanToken
	var runeOffset int32
	position := int32(0)
	for _, field := range strings.Fields(body) {
		word := strings.TrimRight(field, ",.")
		start := runeOffset
		tokens = append(tokens, PlanToken{Position: position, Start: start, End: start + int32(len([]rune(word))), Surface: word, POS: "NOUN"})
		position++
		end := start + int32(len([]rune(word)))
		if punct := strings.TrimPrefix(field, word); punct != "" {
			tokens = append(tokens, PlanToken{Position: position, Start: end, End: end + 1, Surface: punct[:1], POS: "PUNCT"})
			position++
		}
		runeOffset += int32(len([]rune(field))) + 1
	}
	last := position - 1
	in := PlanInput{
		Body:      body,
		Excerpt:   Candidate{TokenStart: 0, TokenEnd: last, Text: body, HasAudio: true},
		Sentences: []Sentence{{Start: 0, End: int32(len([]rune(body))), TokenStart: 0, TokenEnd: last, Text: body}},
		Tokens:    tokens,
	}
	dictation, shadow := pickLines(in)
	if n := len([]rune(dictation.Text)); n > dictationMaxRunes || n < dictationMinRunes {
		t.Fatalf("dictation is %d runes: %q", n, dictation.Text)
	}
	if dictation.TokenStart == 0 && dictation.TokenEnd == last {
		t.Fatal("dictation still spans the whole sentence")
	}
	if shadow != nil && shadow.TokenStart == dictation.TokenStart {
		t.Fatal("shadow repeated the dictation line")
	}
	in.Tokens = nil
	if whole, _ := pickLines(in); whole.Text != body {
		t.Fatal("without tokens the sentence must stay whole")
	}
}
