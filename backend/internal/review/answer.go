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

// AccentSlip reports whether typed differs from correct only by missing
// accents/diaeresis (letter case aside). It is the one Close case that is not
// a typo: the learner knew the word, so callers accept it at reduced credit
// and show the accent instead of forcing a retry.
func AccentSlip(typed, correct string) bool {
	return strings.ToLower(typed) != strings.ToLower(correct) && normalize(typed) == normalize(correct)
}

// AccentSlipWeight is the share of full credit an accent slip earns.
const AccentSlipWeight = 0.8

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

// StrongGlossOverlap reports whether two dictionary glosses are equivalent
// enough to make either lemma a fair answer to the other one's prompt. A
// single shared item in a multi-meaning gloss is deliberately insufficient:
// broad translations such as "good" otherwise connect many words that are
// not interchangeable. Parenthetical usage labels do not affect meaning.
func StrongGlossOverlap(a, b string) bool {
	left, right := glossMeanings(a), glossMeanings(b)
	if len(left) == 0 || len(right) == 0 {
		return false
	}

	shared := 0
	for meaning := range left {
		if _, ok := right[meaning]; ok {
			shared++
		}
	}
	return shared >= 2 || (shared == 1 && len(left) == 1 && len(right) == 1)
}

func glossMeanings(gloss string) map[string]struct{} {
	meanings := make(map[string]struct{})
	var item strings.Builder
	parenthesisDepth := 0
	flush := func() {
		normalized := strings.ToLower(strings.Join(strings.Fields(item.String()), " "))
		if normalized != "" {
			meanings[normalized] = struct{}{}
		}
		item.Reset()
	}

	for _, r := range gloss {
		switch r {
		case '(':
			parenthesisDepth++
		case ')':
			if parenthesisDepth > 0 {
				parenthesisDepth--
			}
		case ',':
			if parenthesisDepth == 0 {
				flush()
			}
		default:
			if parenthesisDepth == 0 {
				item.WriteRune(r)
			}
		}
	}
	flush()
	return meanings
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

// GlossAnswers lists the answers a learner may give for a dictionary gloss.
// Wiktionary writes one sense as a synonym list ("normally; usually; most of
// the time"), so each ,/; separated item is accepted on its own, as is the
// whole gloss. Parenthetical qualifiers are never required, and the leading
// "to" of a verb is optional. Items are lowercased and whitespace-collapsed.
func GlossAnswers(gloss string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		s = strings.ToLower(strings.Join(strings.Fields(s), " "))
		if s == "" {
			return
		}
		for _, v := range []string{s, strings.TrimPrefix(s, "to ")} {
			if _, ok := seen[v]; !ok && v != "" {
				seen[v] = struct{}{}
				out = append(out, v)
			}
		}
	}

	var item, bare strings.Builder
	depth := 0
	flush := func() {
		add(item.String())
		item.Reset()
	}
	for _, r := range gloss {
		switch {
		case r == '(':
			depth++
		case r == ')':
			if depth > 0 {
				depth--
			}
		case depth > 0:
		case r == ',' || r == ';':
			flush()
			bare.WriteRune(r)
		default:
			item.WriteRune(r)
			bare.WriteRune(r)
		}
	}
	flush()
	// The whole gloss, with qualifiers stripped, covers answers that keep a
	// separator ("normally; usually") and are not one of its items.
	add(bare.String())
	return out
}

// MatchesGloss reports whether answer is accepted for gloss, ignoring case,
// punctuation, extra whitespace and parenthetical qualifiers. An answer that
// lists several senses is accepted when every one of them is.
func MatchesGloss(answer, gloss string) bool {
	accepted := make(map[string]struct{})
	for _, a := range GlossAnswers(gloss) {
		accepted[a] = struct{}{}
	}
	for a := range accepted {
		for _, b := range englishBases(a) {
			accepted[b] = struct{}{}
		}
	}
	items := typedItems(answer)
	if len(items) == 0 {
		return false
	}
	for _, item := range items {
		ok := false
		for _, b := range englishBases(item) {
			if _, hit := accepted[b]; hit {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

var subjectPronouns = []string{"i ", "you ", "he ", "she ", "it ", "we ", "they ", "to "}

// englishBases lists the dictionary-form candidates of an English answer, so
// that a conjugated or plural rendering of the prompt ("we compare",
// "companies") matches a base-form gloss ("to compare", "company"). It is a
// rule-based guess: over-generating only widens what is accepted.
func englishBases(s string) []string {
	forms := []string{s}
	for _, p := range subjectPronouns {
		if rest, ok := strings.CutPrefix(s, p); ok && rest != "" {
			forms = append(forms, rest)
		}
	}
	out := append([]string(nil), forms...)
	for _, f := range forms {
		switch {
		case strings.HasSuffix(f, "ies") && len(f) > 4:
			out = append(out, strings.TrimSuffix(f, "ies")+"y")
		case strings.HasSuffix(f, "es") && len(f) > 3:
			out = append(out, strings.TrimSuffix(f, "es"), strings.TrimSuffix(f, "s"))
		case strings.HasSuffix(f, "s") && !strings.HasSuffix(f, "ss") && len(f) > 3:
			out = append(out, strings.TrimSuffix(f, "s"))
		}
		if strings.HasSuffix(f, "ing") && len(f) > 5 {
			stem := strings.TrimSuffix(f, "ing")
			out = append(out, stem, stem+"e")
		}
		if strings.HasSuffix(f, "ed") && len(f) > 4 {
			stem := strings.TrimSuffix(f, "ed")
			out = append(out, stem, stem+"e")
		}
	}
	return out
}

func typedItems(answer string) []string {
	var items []string
	var item strings.Builder
	depth := 0
	flush := func() {
		s := strings.ToLower(strings.Join(strings.Fields(strings.Trim(item.String(), ".,!?¡¿:")), " "))
		if s != "" {
			items = append(items, s)
		}
		item.Reset()
	}
	for _, r := range answer {
		switch {
		case r == '(':
			depth++
		case r == ')':
			if depth > 0 {
				depth--
			}
		case depth > 0:
		case r == ',' || r == ';':
			flush()
		default:
			item.WriteRune(r)
		}
	}
	flush()
	return items
}
