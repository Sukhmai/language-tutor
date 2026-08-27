package vocab

import (
	"math/rand"
	"sort"
	"strings"
)

// MaxContextsPerWord caps how many word_contexts rows are kept per saved
// word, trimmed after passive/backfill capture -- shared between the API
// (save-time backfill) and the worker (passive reappearance capture) so
// both enforce the same cap.
const MaxContextsPerWord = 10

// BackfillContextLimit is how many other occurrences of a word get pulled
// into word_contexts per backfill pass -- shared between the API (SaveWord's
// single-word backfillContexts) and the worker (the bulk probe-seeded
// context backfill) so both pull the same amount of evidence.
const BackfillContextLimit = 5

// DistractorCandidate is one entry in the pool a recognition-mode
// (multiple-choice meaning check) card draws its wrong options from.
type DistractorCandidate struct {
	Lemma         string
	Translation   string
	FrequencyRank int32
	Pos           string
}

// BuildOptions returns target's translation plus n distractors drawn from
// pool, shuffled together, or ok=false if pool doesn't have n usable
// distractors (caller should fall back to a recall-mode card instead).
// Distractors are chosen by closest frequency_rank to target -- keeps
// difficulty roughly matched, since three ultra-common decoys next to a
// rare target word would be trivially guessable -- softly preferring a
// matching part of speech when enough same-POS candidates exist.
func BuildOptions(pool []DistractorCandidate, target DistractorCandidate, n int) (options []string, ok bool) {
	var samePOS, otherPOS []DistractorCandidate
	seenTranslations := map[string]struct{}{normalizedTranslation(target.Translation): {}}
	for _, c := range pool {
		translationKey := normalizedTranslation(c.Translation)
		if c.Lemma == target.Lemma || translationKey == "" {
			continue
		}
		if _, seen := seenTranslations[translationKey]; seen {
			continue
		}
		seenTranslations[translationKey] = struct{}{}
		if target.Pos != "" && c.Pos == target.Pos {
			samePOS = append(samePOS, c)
		} else {
			otherPOS = append(otherPOS, c)
		}
	}

	byRankDistance := func(cands []DistractorCandidate) {
		sort.Slice(cands, func(i, j int) bool {
			return rankDistance(cands[i].FrequencyRank, target.FrequencyRank) <
				rankDistance(cands[j].FrequencyRank, target.FrequencyRank)
		})
	}
	byRankDistance(samePOS)
	byRankDistance(otherPOS)

	candidates := append(samePOS, otherPOS...)
	if len(candidates) < n {
		return nil, false
	}

	options = make([]string, 0, n+1)
	options = append(options, target.Translation)
	for _, c := range candidates[:n] {
		options = append(options, c.Translation)
	}
	rand.Shuffle(len(options), func(i, j int) { options[i], options[j] = options[j], options[i] })
	return options, true
}

func rankDistance(a, b int32) int32 {
	d := a - b
	if d < 0 {
		return -d
	}
	return d
}

func normalizedTranslation(translation string) string {
	return strings.ToLower(strings.TrimSpace(translation))
}
