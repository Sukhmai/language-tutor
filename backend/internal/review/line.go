package review

import (
	"strings"
	"unicode"
)

// CompareLine scores a typed dictation line against the transcript line,
// word by word. Punctuation is ignored and each word is judged leniently
// (see lineWordMatches): accent/case slips, adjacent swaps and, on longer
// words, a single-letter slip all pass, while a clearly different word does
// not. Words are aligned like a diff: a missed, extra or wrong word each costs
// one error, except that extra typed words before the first or after the last
// transcript word are free, since the playback window is padded and can bleed
// in a neighbouring line's words. A transcript word containing a digit ("2",
// "1992") matches any single typed word, since it is heard as a word.
func CompareLine(typed, correct string) (errors, words int) {
	t, c := lineWords(typed), lineWords(correct)
	prev := make([]int, len(t)+1) // no cost for extra words before the line
	curr := make([]int, len(t)+1)
	for i := 1; i <= len(c); i++ {
		curr[0] = i
		insert := 1
		if i == len(c) {
			insert = 0 // extra words after the line
		}
		for j := 1; j <= len(t); j++ {
			substitution := prev[j-1] + 1
			if lineWordMatches(t[j-1], c[i-1]) {
				substitution = prev[j-1]
			}
			curr[j] = min(substitution, prev[j]+1, curr[j-1]+insert)
		}
		prev, curr = curr, prev
	}
	return prev[len(t)], len(c)
}

// minFuzzyWordRunes is the shortest transcript word that tolerates a
// one-letter slip; shorter words are too easily another word entirely.
const minFuzzyWordRunes = 5

// lineWordMatches reports whether a typed word counts as the transcript word:
// numerals match anything, Compare's accent/case/swap slips pass, and words of
// minFuzzyWordRunes or more also pass within one edit.
func lineWordMatches(typed, correct string) bool {
	if strings.ContainsFunc(correct, unicode.IsDigit) || Compare(typed, correct) != Incorrect {
		return true
	}
	nt, nc := []rune(normalize(typed)), []rune(normalize(correct))
	return len(nc) >= minFuzzyWordRunes && withinOneEdit(nt, nc)
}

// withinOneEdit reports whether a and b differ by at most one inserted,
// deleted or substituted rune.
func withinOneEdit(a, b []rune) bool {
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a)-len(b) > 1 {
		return false
	}
	i := 0
	for i < len(b) && a[i] == b[i] {
		i++
	}
	if i == len(b) {
		return true
	}
	if len(a) == len(b) {
		return string(a[i+1:]) == string(b[i+1:])
	}
	return string(a[i+1:]) == string(b[i:])
}

// LineAccepted is the dictation pass mark: exact word-for-word below four
// words, then one slip per four words.
func LineAccepted(typed, correct string) bool {
	errors, words := CompareLine(typed, correct)
	return errors <= words/4
}

func lineWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
