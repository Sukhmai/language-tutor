package review

import "strings"

// CheckResult classifies a typed answer against the surface form it was
// shown from.
type CheckResult int

const (
	Incorrect CheckResult = iota
	Close                 // accent/case-only diff, or a single-character typo
	Exact
)

var accentStrip = strings.NewReplacer(
	"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u",
)

// normalize lowercases and strips acute-accent/diaeresis diacritics for
// comparison. ñ is deliberately left alone -- it's a distinct Spanish
// letter, not an accented n, so "año" and "ano" must never compare equal.
func normalize(s string) string {
	return accentStrip.Replace(strings.ToLower(s))
}

// Compare classifies a typed answer against the correct surface form.
// Exact requires a byte-for-byte match (including accents/case). Close
// covers an accent/case-only difference, or a single adjacent-character
// transposition (the classic fat-finger swap) after normalizing -- so a
// typo gets one retry instead of being silently accepted or immediately
// marked wrong. Deliberately *not* a general edit-distance-1 rule: Spanish
// verb conjugations routinely differ from each other by exactly one
// substituted vowel (hablo/hablé/habla/hable), so treating any
// single-substitution as "close" would forgive genuine wrong-conjugation
// mistakes, not just typos. Anything else is Incorrect.
func Compare(typed, correct string) CheckResult {
	if typed == correct {
		return Exact
	}

	nt, nc := normalize(typed), normalize(correct)
	if nt == nc || isAdjacentTransposition(nt, nc) {
		return Close
	}
	return Incorrect
}

// MatchesTranslation reports whether selected (an MCQ option picked
// verbatim from ReviewCard.options) matches the correct translation or any
// alt translation, case/whitespace-insensitive. Recognition mode has no
// Close/retry concept -- the option set is fixed and exact by
// construction, unlike typed recall input.
func MatchesTranslation(selected, correct string, alts []string) bool {
	ns := strings.ToLower(strings.TrimSpace(selected))
	if ns == strings.ToLower(strings.TrimSpace(correct)) {
		return true
	}
	for _, alt := range alts {
		if ns == strings.ToLower(strings.TrimSpace(alt)) {
			return true
		}
	}
	return false
}

// isAdjacentTransposition reports whether b is exactly a with two
// neighboring runes swapped.
func isAdjacentTransposition(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	if len(ra) != len(rb) {
		return false
	}

	first := -1
	for i := range ra {
		if ra[i] != rb[i] {
			first = i
			break
		}
	}
	if first < 0 || first+1 >= len(ra) {
		return false
	}
	if ra[first] != rb[first+1] || ra[first+1] != rb[first] {
		return false
	}
	return string(ra[first+2:]) == string(rb[first+2:])
}
