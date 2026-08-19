package vocab

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const sentenceBoundaries = ".!?\n"

// ExtractSnippet widens [start, end) (codepoint offsets into content, as
// stored on text_tokens) out to the nearest sentence boundaries, so a saved
// word is captured with the sentence it appeared in rather than just its
// own surface form. Doesn't handle abbreviations (e.g. "Sr.") splitting a
// sentence early -- acceptable for v1, no NLP dependency needed.
func ExtractSnippet(content string, start, end int32) string {
	snippet, _, _ := ExtractSnippetWithOffsets(content, start, end)
	return snippet
}

// ExtractSnippetWithOffsets does the same widening as ExtractSnippet, but
// also returns [start, end) relative to the *returned snippet* rather than
// to content -- what a caller needs to locate the target word within the
// snippet it just received (e.g. to blank it out for a review card).
func ExtractSnippetWithOffsets(content string, start, end int32) (snippet string, snippetStart, snippetEnd int32) {
	runes := []rune(content)
	n := int32(len(runes))
	if start < 0 {
		start = 0
	}
	if end > n {
		end = n
	}
	if start > end {
		start = end
	}

	from := start
	for from > 0 && !strings.ContainsRune(sentenceBoundaries, runes[from-1]) {
		from--
	}

	to := end
	for to < n && !strings.ContainsRune(sentenceBoundaries, runes[to]) {
		to++
	}
	if to < n {
		to++ // include the boundary punctuation itself
	}

	untrimmed := string(runes[from:to])
	trimmed := strings.TrimLeftFunc(untrimmed, unicode.IsSpace)
	leadingTrimmed := int32(len([]rune(untrimmed))) - int32(len([]rune(trimmed)))
	trimmed = strings.TrimRightFunc(trimmed, unicode.IsSpace)

	return trimmed, start - from - leadingTrimmed, end - from - leadingTrimmed
}

// SentenceBounds returns the target sentence's bounds within content, for
// the same [start, end) token span ExtractSnippetWithOffsets takes. It is
// the content-relative counterpart of that function's snippet-relative
// offsets, and is what ExtractPassage needs to widen outward from -- derived
// from the same call so the passage always lines up with the snippet the
// card's blank was cut from.
func SentenceBounds(content string, start, end int32) (sentStart, sentEnd int32) {
	snippet, snippetStart, _ := ExtractSnippetWithOffsets(content, start, end)
	sentStart = start - snippetStart
	return sentStart, sentStart + int32(len([]rune(snippet)))
}

// PassageOptions bounds how much text ExtractPassage puts around the target
// sentence. The defaults live at the single call site (api.ListDueWords) so
// the numbers stay next to the design they were chosen for.
type PassageOptions struct {
	SentencesBefore int    // whole sentences to prepend
	SentencesAfter  int    // whole sentences to append
	MaxRunes        int    // hard cap on the whole passage, including the target sentence
	Answer          string // the target's surface form; sentences repeating it are dropped
}

// ExtractPassage widens the target sentence [sentStart, sentEnd) outward by
// whole sentences, using the same boundary rule as ExtractSnippetWithOffsets,
// and returns the text on either side plus the passage's bounds in content.
// The target sentence itself is deliberately *not* returned: callers already
// have it split around the blank, and returning it here would put the answer
// back into the response.
//
// Sentences containing opts.Answer are dropped rather than masked, and
// dropping stops there -- a passage that skipped a sentence in the middle
// would read as the learner's own text with a hole in it. Same for the rune
// cap: widening stops at the first sentence that doesn't fit, so the passage
// is always a contiguous run of whole sentences around the target.
func ExtractPassage(content string, sentStart, sentEnd int32, opts PassageOptions) (leadIn, leadOut string, passageStart, passageEnd int32) {
	runes := []rune(content)
	n := int32(len(runes))
	sentStart = clamp(sentStart, 0, n)
	sentEnd = clamp(sentEnd, sentStart, n)

	budget := opts.MaxRunes - int(sentEnd-sentStart)
	passageStart, passageEnd = sentStart, sentEnd

	for i := 0; i < opts.SentencesBefore; i++ {
		from := prevSentenceStart(runes, passageStart)
		if from == passageStart || !fits(runes, from, passageStart, budget, opts.Answer) {
			break
		}
		budget -= int(passageStart - from)
		passageStart = from
	}

	for i := 0; i < opts.SentencesAfter; i++ {
		to := nextSentenceEnd(runes, passageEnd, n)
		if to == passageEnd || !fits(runes, passageEnd, to, budget, opts.Answer) {
			break
		}
		budget -= int(to - passageEnd)
		passageEnd = to
	}

	// Trim only the outer edges. The inner edges butt against the target
	// sentence, and their whitespace is the space between it and its
	// neighbours -- eating that would run the words together on screen.
	leadIn = strings.TrimLeftFunc(string(runes[passageStart:sentStart]), unicode.IsSpace)
	passageStart = sentStart - int32(len([]rune(leadIn)))
	leadOut = strings.TrimRightFunc(string(runes[sentEnd:passageEnd]), unicode.IsSpace)
	passageEnd = sentEnd + int32(len([]rune(leadOut)))

	return leadIn, leadOut, passageStart, passageEnd
}

// fits reports whether runes[from:to) is within budget and safe to show --
// i.e. it doesn't repeat the answer. An empty answer disables the check.
func fits(runes []rune, from, to int32, budget int, answer string) bool {
	if int(to-from) > budget {
		return false
	}
	return answer == "" || !containsWord(string(runes[from:to]), answer)
}

// containsWord reports whether word occurs in text as a whole word,
// case-insensitively. Bounded by "not a letter or digit" rather than by a
// space, so trailing punctuation ("iba,") still counts as an occurrence.
func containsWord(text, word string) bool {
	lowerText := strings.ToLower(text)
	lowerWord := strings.ToLower(word)
	if lowerWord == "" {
		return false
	}

	for offset := 0; ; {
		index := strings.Index(lowerText[offset:], lowerWord)
		if index < 0 {
			return false
		}
		index += offset
		if isWordBoundary(lowerText, index) && isWordBoundary(lowerText, index+len(lowerWord)) {
			return true
		}
		offset = index + len(lowerWord)
		if offset >= len(lowerText) {
			return false
		}
	}
}

// isWordBoundary reports whether the rune starting at index (or, for index
// == 0/len, the edge of the string) is a word boundary.
func isWordBoundary(text string, index int) bool {
	if index <= 0 || index >= len(text) {
		return true
	}
	before, _ := utf8.DecodeLastRuneInString(text[:index])
	after, _ := utf8.DecodeRuneInString(text[index:])
	return !isWordRune(before) || !isWordRune(after)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// prevSentenceStart returns the start of the sentence preceding from, or
// from itself when nothing precedes it. from is a *trimmed* sentence start,
// so the run behind it is inter-sentence whitespace and then the previous
// sentence's boundary punctuation -- both have to be stepped over before the
// walk back can begin. ("\n" is both whitespace and a boundary; skipping it
// as whitespace is what lets a passage cross a paragraph break.)
func prevSentenceStart(runes []rune, from int32) int32 {
	i := from
	for i > 0 && unicode.IsSpace(runes[i-1]) {
		i--
	}
	for i > 0 && strings.ContainsRune(sentenceBoundaries, runes[i-1]) {
		i--
	}
	if i == 0 {
		return from
	}
	for i > 0 && !strings.ContainsRune(sentenceBoundaries, runes[i-1]) {
		i--
	}
	return i
}

// nextSentenceEnd returns the end of the sentence following from (its
// boundary punctuation included), or from itself when nothing follows.
func nextSentenceEnd(runes []rune, from, n int32) int32 {
	i := from
	for i < n && unicode.IsSpace(runes[i]) {
		i++
	}
	if i >= n {
		return from
	}
	for i < n && !strings.ContainsRune(sentenceBoundaries, runes[i]) {
		i++
	}
	if i < n {
		i++ // include the boundary punctuation itself
	}
	return i
}

func clamp(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
