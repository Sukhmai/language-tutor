package storm

import (
	"regexp"
	"strings"
)

// maxGlossWords is the longest answer Storm is willing to show as the
// expected translation. Longer dictionary definitions stay accepted by the
// grader (frontend/src/lib/practice/storm.ts) but never lead a prompt.
const maxGlossWords = 2

var (
	quotedMeaning = regexp.MustCompile(`\(“([^”]+)”\)`)
	leadsWithOf   = regexp.MustCompile(`(?i)^[^“]*\bof\b`)
	bracketNote   = regexp.MustCompile(`\[[^\]]*\]`)
	parenNote     = regexp.MustCompile(`\([^()]*\)`)
	glossSplit    = regexp.MustCompile(`[;,/]`)
	leadingFiller = regexp.MustCompile(`^(?:to|the|a|an) `)
)

// senseMeaning mirrors senseMeaning in storm.ts: senses that lead with a
// pointer to another entry ("female equivalent of sobrino: niece") are
// reduced to the meaning they point at.
func senseMeaning(sense string) string {
	if m := quotedMeaning.FindStringSubmatch(sense); m != nil && leadsWithOf.MatchString(sense) {
		return m[1]
	}
	if i := strings.Index(sense, ": "); i > 0 && len(strings.Fields(sense[:i])) <= 6 {
		return sense[i+2:]
	}
	return sense
}

// glossParts mirrors glossParts in storm.ts, plus the leading to/a/the the
// grader strips, so word counts match what the learner would type.
func glossParts(sense string) []string {
	s := bracketNote.ReplaceAllString(senseMeaning(sense), " ")
	for prev := ""; prev != s; {
		prev = s
		s = parenNote.ReplaceAllString(s, " ")
	}
	var out []string
	for _, p := range glossSplit.Split(s, -1) {
		p = strings.Join(strings.Fields(p), " ")
		if stripped := leadingFiller.ReplaceAllString(p, ""); stripped != "" {
			p = stripped
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ShortPrimaryGlosses returns the glosses of a word's primary sense
// (senses[0]) that are at most maxGlossWords words: what the prompt may
// display. Empty means the primary definition has nothing typeable ("a title
// of respect to a man, prefixed to first names"), so the word is not a good
// target, and promoting a later, rarer sense would teach the wrong meaning.
func ShortPrimaryGlosses(senses []string) []string {
	if len(senses) == 0 {
		return nil
	}
	var out []string
	for _, p := range glossParts(senses[0]) {
		if len(strings.Fields(p)) <= maxGlossWords {
			out = append(out, p)
		}
	}
	return out
}

// HasShortPrimary reports whether the primary sense has a typeable gloss.
func HasShortPrimary(senses []string) bool { return len(ShortPrimaryGlosses(senses)) > 0 }

// FilterTypable drops words whose primary sense is not short.
func FilterTypable(pool []Word) []Word {
	out := make([]Word, 0, len(pool))
	for _, w := range pool {
		if HasShortPrimary(w.Senses) {
			out = append(out, w)
		}
	}
	return out
}
