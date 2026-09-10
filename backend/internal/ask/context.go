package ask

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/sukhmai/language-tutor/internal/db"
)

// ErrEmptySelection is returned when the requested token range contains no
// word tokens (only punctuation / whitespace).
var ErrEmptySelection = errors.New("ask: selection contains no words")

const maxTokenLines = 40

// BuildContextBlock renders the grounding block prepended to the learner's
// first question. It gives the tutor agent the selected phrase, its sentence,
// and per-token linguistic data (lemma, POS, morphology, frequency rank,
// dictionary senses) already computed at analysis time — so answers are
// grounded in this text rather than guessed.
//
// tokens must be every token of the text ordered by position; sents may be
// empty (texts that have not been translated yet), in which case the sentence
// is recovered by widening to the nearest sentence-terminal punctuation.
func BuildContextBlock(text *db.Text, tokens []*db.TextToken, sents []*db.TextSentenceTranslation, start, end int32) (string, error) {
	if start > end {
		start, end = end, start
	}

	byPos := make(map[int32]*db.TextToken, len(tokens))
	for _, t := range tokens {
		byPos[t.Position] = t
	}
	startTok, endTok := byPos[start], byPos[end]
	if startTok == nil || endTok == nil {
		return "", fmt.Errorf("ask: token range %d..%d out of bounds", start, end)
	}

	content := []rune(text.Content)
	phrase := runeSlice(content, startTok.StartOffset, endTok.EndOffset)
	phrase = strings.TrimSpace(phrase)
	if phrase == "" {
		return "", ErrEmptySelection
	}

	// Selected word tokens (skip pure punctuation).
	var selected []*db.TextToken
	for pos := start; pos <= end; pos++ {
		if t := byPos[pos]; t != nil && !isPunct(t) {
			selected = append(selected, t)
		}
	}
	if len(selected) == 0 {
		return "", ErrEmptySelection
	}

	sentence := sentenceFor(sents, start, end)
	if sentence == "" {
		sentence = strings.TrimSpace(widenToSentence(content, tokens, start, end))
	}

	var b strings.Builder
	b.WriteString("CONTEXT\n")
	fmt.Fprintf(&b, "language: %s\n", orUnknown(text.Language))
	fmt.Fprintf(&b, "explanation_language: %s\n", orUnknown(text.TargetLanguage))
	fmt.Fprintf(&b, "phrase: %q\n", phrase)
	if sentence != "" && sentence != phrase {
		fmt.Fprintf(&b, "sentence: %q\n", sentence)
	}
	b.WriteString("tokens:\n")
	for i, t := range selected {
		if i >= maxTokenLines {
			fmt.Fprintf(&b, "  - … (%d more)\n", len(selected)-maxTokenLines)
			break
		}
		fmt.Fprintf(&b, "  - surface: %s  lemma: %s  pos: %s  morph: %s  freq_rank: %s",
			t.Surface, orDash(t.Lemma), orDash(t.Pos), morph(t), freqRank(t.FrequencyRank))
		if s := senses(t); s != "" {
			fmt.Fprintf(&b, "  senses: %s", s)
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func runeSlice(r []rune, lo, hi int32) string {
	if lo < 0 {
		lo = 0
	}
	if int(hi) > len(r) {
		hi = int32(len(r))
	}
	if lo >= hi {
		return ""
	}
	return string(r[lo:hi])
}

func isPunct(t *db.TextToken) bool {
	if strings.EqualFold(t.Pos, "PUNCT") || strings.EqualFold(t.Pos, "SPACE") || strings.EqualFold(t.Pos, "SYM") {
		return true
	}
	for _, r := range t.Surface {
		if unicode.IsLetter(r) || unicode.IsMark(r) {
			return false
		}
	}
	return true
}

func morph(t *db.TextToken) string {
	var parts []string
	for _, kv := range []struct{ k, v string }{
		{"Tense", t.Tense}, {"Mood", t.Mood}, {"Person", t.Person}, {"Number", t.Number},
	} {
		if kv.v != "" {
			parts = append(parts, kv.k+"="+kv.v)
		}
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, "|")
}

func senses(t *db.TextToken) string {
	var out []string
	if t.Translation != "" {
		out = append(out, t.Translation)
	}
	for _, a := range t.AltTranslations {
		if a != "" && a != t.Translation {
			out = append(out, a)
		}
	}
	return strings.Join(out, "; ")
}

func freqRank(r int32) string {
	if r <= 0 {
		return "?"
	}
	return fmt.Sprintf("%d", r)
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// sentenceFor joins every sentence-translation row whose token span overlaps
// [start,end], in position order.
func sentenceFor(sents []*db.TextSentenceTranslation, start, end int32) string {
	var hits []*db.TextSentenceTranslation
	for _, s := range sents {
		if s.TokenStart <= end && s.TokenEnd >= start {
			hits = append(hits, s)
		}
	}
	if len(hits) == 0 {
		return ""
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Position < hits[j].Position })
	parts := make([]string, len(hits))
	for i, h := range hits {
		parts[i] = strings.TrimSpace(h.SourceText)
	}
	return strings.Join(parts, " ")
}

// widenToSentence recovers a sentence from raw content by expanding the
// selection outward to the nearest sentence-terminal punctuation token on each
// side. Falls back to the whole content when none is found.
func widenToSentence(content []rune, tokens []*db.TextToken, start, end int32) string {
	ordered := make([]*db.TextToken, len(tokens))
	copy(ordered, tokens)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Position < ordered[j].Position })

	startIdx, endIdx := -1, -1
	for i, t := range ordered {
		if t.Position == start {
			startIdx = i
		}
		if t.Position == end {
			endIdx = i
		}
	}
	if startIdx == -1 || endIdx == -1 {
		return string(content)
	}

	lo := int32(0)
	for i := startIdx - 1; i >= 0; i-- {
		if isTerminal(ordered[i].Surface) {
			lo = ordered[i].EndOffset
			break
		}
	}
	hi := int32(len(content))
	for i := endIdx + 1; i < len(ordered); i++ {
		if isTerminal(ordered[i].Surface) {
			hi = ordered[i].EndOffset
			break
		}
	}
	return runeSlice(content, lo, hi)
}

func isTerminal(surface string) bool {
	switch strings.TrimSpace(surface) {
	case ".", "?", "!", "…", "。", "？", "！":
		return true
	default:
		return false
	}
}
