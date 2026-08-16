package vocab

import (
	"strings"
	"unicode"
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
