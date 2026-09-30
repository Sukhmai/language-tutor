package review

import (
	"strings"
	"unicode"
)

// CompareLine scores a typed dictation line against the transcript line,
// word by word. Punctuation is ignored, each word is judged with Compare
// (so accent/case slips and adjacent swaps pass, a different conjugation
// does not), and words are aligned like a diff: a missed, extra or wrong
// word each costs one error. A transcript word containing a digit ("2",
// "1992") matches any single typed word, since it is heard as a word.
func CompareLine(typed, correct string) (errors, words int) {
	t, c := lineWords(typed), lineWords(correct)
	prev := make([]int, len(t)+1)
	curr := make([]int, len(t)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(c); i++ {
		curr[0] = i
		numeric := strings.ContainsFunc(c[i-1], unicode.IsDigit)
		for j := 1; j <= len(t); j++ {
			substitution := prev[j-1] + 1
			if numeric || Compare(t[j-1], c[i-1]) != Incorrect {
				substitution = prev[j-1]
			}
			curr[j] = min(substitution, prev[j]+1, curr[j-1]+1)
		}
		prev, curr = curr, prev
	}
	return prev[len(t)], len(c)
}

// LineAccepted is the dictation pass mark: exact word-for-word below eight
// words, then one slip per eight words.
func LineAccepted(typed, correct string) bool {
	errors, words := CompareLine(typed, correct)
	return errors <= words/8
}

func lineWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
