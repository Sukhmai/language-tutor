package videopractice

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Item kinds stored in video_practice_items.kind.
const (
	KindDictation     = "dictation"
	KindShadow        = "shadow"
	KindComprehension = "comprehension"
	KindMeaning       = "meaning"
	KindUse           = "use"
	KindRecognition   = "recognition"
	KindCloze         = "cloze"
)

// Sections reuse the review runner's arc groups so a video set's progress
// arc has the same shape as a review set's.
const (
	SectionWarmup     = "warmup"
	SectionFocus      = "focus"
	SectionProduction = "production"
	SectionClose      = "transfer"
)

// ComprehensionSlots is how many model-written questions a set asks for.
const ComprehensionSlots = 2

// shadowMaxRunes keeps the line to repeat short enough to say in one breath.
const shadowMaxRunes = 80

// Dictation and shadow lines are single breaths of audio. A sentence longer
// than dictationMaxRunes (a transcript run-on can be 300+ characters, 25s of
// audio) is split at clause punctuation into chunks of roughly
// dictationMinRunes..dictationMaxRunes.
const (
	dictationMaxRunes = 110
	dictationMinRunes = 40
)

// PlanToken is one token of the excerpt, punctuation included, so long
// sentences can be cut at clause boundaries.
type PlanToken struct {
	Position   int32
	Start, End int32 // rune offsets into the text body
	Surface    string
	POS        string
}

// PlanWord is one content-word occurrence inside the excerpt.
type PlanWord struct {
	Position     int32
	Start, End   int32 // rune offsets into the text body
	Surface      string
	Lemma        string
	Translation  string
	POS          string
	Rank         int32
	Lexeme       string // empty when the token has no lexeme
	Alternatives []string
	Saved        bool
	// The learner's saved word: its id, status tier, composite mastery and
	// per-skill mastery.
	UserWordID         string
	Status             string
	Mastery            float64
	RecognitionMastery float64
	RecallMastery      float64
}

type PlanInput struct {
	Body      string
	Excerpt   Candidate
	Sentences []Sentence  // the excerpt's sentences, in order
	Words     []PlanWord  // content words, in position order
	Tokens    []PlanToken // every excerpt token in position order; optional, enables clause splitting
	// Options returns shuffled recognition options (the word's translation
	// plus distractors) or ok=false when no distractors are available.
	Options func(PlanWord) (options []string, ok bool)
}

type PlannedItem struct {
	Kind       string
	Prompt     map[string]any // sent to the client
	Answer     map[string]any // withheld until the item is completed
	Word       *PlanWord      // nil for line and comprehension items
	TokenStart int32
	TokenEnd   int32
	Status     string // "ready", or "pending" for comprehension slots
}

func dictationItem(in PlanInput, line Sentence) PlannedItem {
	instruction := "Write what you hear"
	if !in.Excerpt.HasAudio {
		instruction = "Write one line you remember from the excerpt"
	}
	return PlannedItem{
		Kind:       KindDictation,
		Prompt:     map[string]any{"instruction": instruction, "has_audio": in.Excerpt.HasAudio, "section": SectionWarmup},
		Answer:     map[string]any{"text": line.Text},
		TokenStart: line.TokenStart, TokenEnd: line.TokenEnd, Status: "ready",
	}
}

func comprehensionSlot(in PlanInput) PlannedItem {
	return PlannedItem{
		Kind:       KindComprehension,
		Prompt:     map[string]any{"instruction": "Question being prepared", "section": SectionFocus},
		Answer:     map[string]any{},
		TokenStart: in.Excerpt.TokenStart, TokenEnd: in.Excerpt.TokenEnd, Status: "pending",
	}
}

func shadowItem(line Sentence) PlannedItem {
	return PlannedItem{
		Kind:       KindShadow,
		Prompt:     map[string]any{"instruction": "Say this short line after listening", "text": line.Text, "section": SectionClose},
		Answer:     map[string]any{},
		TokenStart: line.TokenStart, TokenEnd: line.TokenEnd, Status: "ready",
	}
}

func recognitionItem(word *PlanWord, options []string) PlannedItem {
	answer := 0
	for i, option := range options {
		if option == word.Translation {
			answer = i
		}
	}
	return wordItem(KindRecognition, word,
		map[string]any{"instruction": "What does this word mean?", "word": word.Lemma, "options": options, "section": SectionWarmup},
		map[string]any{"correct": strconv.Itoa(answer)})
}

func clozeItem(in PlanInput, word *PlanWord) PlannedItem {
	sentence := sentenceFor(in.Sentences, word.Position)
	runes := []rune(in.Body)
	before := strings.TrimLeft(string(runes[clamp(int(sentence.Start), len(runes)):clamp(int(word.Start), len(runes))]), " \t\n")
	after := strings.TrimRight(string(runes[clamp(int(word.End), len(runes)):clamp(int(sentence.End), len(runes))]), " \t\n")
	return wordItem(KindCloze, word,
		map[string]any{"instruction": "Fill in the missing word", "before": before, "after": after, "hint": word.Translation, "has_audio": in.Excerpt.HasAudio, "audio_start": sentence.TokenStart, "audio_end": sentence.TokenEnd, "section": SectionFocus},
		map[string]any{"text": word.Surface, "lemma": word.Lemma})
}

func meaningItem(in PlanInput, word *PlanWord) PlannedItem {
	return wordItem(KindMeaning, word,
		map[string]any{"instruction": "What does this word mean here?", "word": word.Surface, "lemma": word.Lemma, "sentence": in.Excerpt.Text, "section": SectionFocus},
		map[string]any{"translation": word.Translation, "alternatives": strings.Join(word.Alternatives, "|")})
}

func useItem(word *PlanWord) PlannedItem {
	return wordItem(KindUse, word,
		map[string]any{"instruction": "Write a new sentence using this word", "word": word.Lemma, "meaning": word.Translation, "needs_save": !word.Saved, "section": SectionProduction},
		map[string]any{"lemma": word.Lemma, "translation": word.Translation})
}

func wordItem(kind string, word *PlanWord, prompt, answer map[string]any) PlannedItem {
	return PlannedItem{Kind: kind, Prompt: prompt, Answer: answer, Word: word, TokenStart: word.Position, TokenEnd: word.Position, Status: "ready"}
}

// pickLines chooses the shadow line (the shortest short line, audio only)
// and a dictation line, preferring a different sentence from the shadow.
func pickLines(in PlanInput) (dictation Sentence, shadow *Sentence) {
	lines := make([]Sentence, 0, len(in.Sentences))
	for _, s := range in.Sentences {
		if strings.TrimSpace(s.Text) == "" {
			continue
		}
		if len([]rune(s.Text)) > dictationMaxRunes {
			lines = append(lines, splitClauses(in, s)...)
		} else {
			lines = append(lines, s)
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return len([]rune(lines[i].Text)) < len([]rune(lines[j].Text)) })
	if in.Excerpt.HasAudio && len(lines) > 0 && len([]rune(lines[0].Text)) <= shadowMaxRunes {
		shadow = &lines[0]
	}
	switch {
	case shadow != nil && len(lines) > 1:
		dictation = lines[1]
	case len(lines) > 0:
		dictation = lines[0]
	default:
		dictation = Sentence{TokenStart: in.Excerpt.TokenStart, TokenEnd: in.Excerpt.TokenEnd, Text: in.Excerpt.Text}
	}
	return dictation, shadow
}

// splitClauses cuts a long sentence after commas, semicolons and colons and
// greedily regroups the clauses into chunks of up to dictationMaxRunes (a chunk
// under dictationMinRunes keeps absorbing the next clause). A short tail is
// folded into the previous chunk. Each chunk is a Sentence over its own token
// range, so its audio is just that stretch. It returns the sentence unchanged
// when there are no tokens or no clause boundary to cut at.
func splitClauses(in PlanInput, s Sentence) []Sentence {
	var toks []PlanToken
	for _, t := range in.Tokens {
		if t.Position >= s.TokenStart && t.Position <= s.TokenEnd && t.POS != "SPACE" {
			toks = append(toks, t)
		}
	}
	if len(toks) == 0 {
		return []Sentence{s}
	}
	// Clauses as [first, last] indexes into toks, each ending at a boundary.
	var clauses [][2]int
	first := 0
	for i, t := range toks {
		if t.POS == "PUNCT" && (t.Surface == "," || t.Surface == ";" || t.Surface == ":") || i == len(toks)-1 {
			clauses = append(clauses, [2]int{first, i})
			first = i + 1
		}
	}
	if len(clauses) < 2 {
		return []Sentence{s}
	}
	span := func(a, b int) int { return int(toks[b].End - toks[a].Start) }
	var chunks [][2]int
	cur := clauses[0]
	for _, c := range clauses[1:] {
		if span(cur[0], cur[1]) < dictationMinRunes || span(cur[0], c[1]) <= dictationMaxRunes {
			cur[1] = c[1]
			continue
		}
		chunks = append(chunks, cur)
		cur = c
	}
	if n := len(chunks); n > 0 && span(cur[0], cur[1]) < dictationMinRunes {
		chunks[n-1][1] = cur[1]
	} else {
		chunks = append(chunks, cur)
	}
	if len(chunks) < 2 {
		return []Sentence{s}
	}
	runes := []rune(in.Body)
	out := make([]Sentence, 0, len(chunks))
	for _, c := range chunks {
		start, end := int(toks[c[0]].Start), int(toks[c[1]].End)
		out = append(out, Sentence{
			Start: toks[c[0]].Start, End: toks[c[1]].End,
			TokenStart: toks[c[0]].Position, TokenEnd: toks[c[1]].Position,
			Text: strings.TrimSpace(string(runes[clamp(start, len(runes)):clamp(end, len(runes))])),
		})
	}
	return out
}

// practicable drops tokens the tagger lets through as content words but
// that make poor exercises: numbers ("1992" tagged NOUN) and proper nouns
// ("París" analyzed as a form of parir). A capital is only taken as a name
// when it is not the first word of its sentence.
func practicable(in PlanInput, w *PlanWord) bool {
	if strings.ContainsFunc(w.Surface, unicode.IsDigit) {
		return false
	}
	first, _ := utf8.DecodeRuneInString(w.Surface)
	if !unicode.IsUpper(first) {
		return true
	}
	s := sentenceFor(in.Sentences, w.Position)
	runes := []rune(in.Body)
	lead := string(runes[clamp(int(s.Start), len(runes)):clamp(int(w.Start), len(runes))])
	return !strings.ContainsFunc(lead, unicode.IsLetter)
}

func sentenceFor(sentences []Sentence, position int32) Sentence {
	for _, s := range sentences {
		if position >= s.TokenStart && position <= s.TokenEnd {
			return s
		}
	}
	return Sentence{}
}
