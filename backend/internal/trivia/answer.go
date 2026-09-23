package trivia

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var articles = map[string]bool{
	"el": true, "la": true, "los": true, "las": true, "un": true, "una": true, "unos": true, "unas": true,
}

func NormalizeAnswer(value string) string {
	value = strings.ToLower(norm.NFD.String(strings.TrimSpace(value)))
	var b strings.Builder
	lastSpace := true
	for _, r := range value {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	parts := strings.Fields(b.String())
	for len(parts) > 1 && articles[parts[0]] {
		parts = parts[1:]
	}
	return strings.Join(parts, " ")
}

// MatchAnswer accepts Spanish only. The English gloss is resolution content,
// never an answer candidate; variants are curated Spanish forms and fuzzy
// matching remains deliberately conservative.
func MatchAnswer(q Question, submitted string) (bool, string) {
	got := NormalizeAnswer(submitted)
	if got == "" {
		return false, "none"
	}
	if got == NormalizeAnswer(q.AnswerES) {
		return true, "exact"
	}
	for _, candidate := range q.Aliases {
		if got == NormalizeAnswer(candidate) {
			return true, "variant"
		}
	}
	for _, candidate := range append([]string{q.AnswerES}, q.Aliases...) {
		want := NormalizeAnswer(candidate)
		limit := 0
		if len([]rune(want)) >= 10 {
			limit = 2
		} else if len([]rune(want)) >= 5 {
			limit = 1
		}
		if limit > 0 && levenshteinWithin(got, want, limit) {
			return true, "fuzzy"
		}
	}
	return false, "none"
}

func Adjudicate(q Question, responseKind, submitted string, clueIndex int32) (result, matchType string, points int32) {
	if responseKind == "no_buzz" {
		return "no_buzz", "none", 0
	}
	if responseKind == "timeout" {
		return "timeout", "none", 0
	}
	if correct, matched := MatchAnswer(q, submitted); correct {
		return "correct", matched, 1
	}
	return "incorrect", "none", 0
}

// ContainsAnswer is the deterministic leak check used for reviewed and
// generated content. It compares normalized word sequences, catching accents,
// articles, and simple Spanish inflections without substring false positives.
func ContainsAnswer(text, answer string, variants []string) bool {
	hay := " " + NormalizeAnswer(text) + " "
	for _, candidate := range append([]string{answer}, variants...) {
		needle := NormalizeAnswer(candidate)
		if needle != "" && strings.Contains(hay, " "+needle+" ") {
			return true
		}
		// Conservative inflection check for content lexemes.
		stem := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(needle, "ar"), "er"), "ir")
		if len([]rune(stem)) >= 4 {
			for _, word := range strings.Fields(hay) {
				if strings.HasPrefix(word, stem) {
					return true
				}
			}
		}
	}
	return false
}

func levenshteinWithin(a, b string, limit int) bool {
	ar, br := []rune(a), []rune(b)
	if d := len(ar) - len(br); d > limit || d < -limit {
		return false
	}
	prev := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i, ca := range ar {
		cur := make([]int, len(br)+1)
		cur[0] = i + 1
		rowMin := cur[0]
		for j, cb := range br {
			cost := 0
			if ca != cb {
				cost = 1
			}
			cur[j+1] = min3(cur[j]+1, prev[j+1]+1, prev[j]+cost)
			if cur[j+1] < rowMin {
				rowMin = cur[j+1]
			}
		}
		if rowMin > limit {
			return false
		}
		prev = cur
	}
	return prev[len(br)] <= limit
}

func min3(a, b, c int) int {
	if a < b && a < c {
		return a
	}
	if b < c {
		return b
	}
	return c
}
