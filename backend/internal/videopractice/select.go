package videopractice

import (
	"math"
	"sort"
	"strings"
)

type Token struct {
	Position         int32
	Start, End       int
	POS              string
	Saved, Inspected bool
	Rank             int
	Timed            bool
	StartMS, EndMS   int
}
type Sentence struct {
	Start, End, TokenStart, TokenEnd int32
	Text, Translation                string
}
type Candidate struct {
	TokenStart, TokenEnd int32
	StartMS, EndMS       int
	Text, Translation    string
	HasAudio             bool
	Score                int
}

func content(pos string) bool {
	switch strings.ToUpper(pos) {
	case "NOUN", "VERB", "ADJ", "ADV":
		return true
	}
	return false
}

// Candidates uses complete, consecutive sentences from a single paragraph.
// Audio-less passages use a conservative word-count duration estimate.
func Candidates(body string, sentences []Sentence, tokens []Token, boundaryRank int) []Candidate {
	var out []Candidate
	runes := []rune(body)
	for i := range sentences {
		for j := i; j < len(sentences) && j < i+5; j++ {
			if j > i {
				if sentences[j-1].End > sentences[j].Start {
					break
				}
				gapStart := clamp(int(sentences[j-1].End), len(runes))
				gapEnd := clamp(int(sentences[j].Start), len(runes))
				gap := string(runes[gapStart:gapEnd])
				if strings.Contains(gap, "\n\n") || strings.TrimSpace(gap) != "" {
					break
				}
			}
			start, end := sentences[i].TokenStart, sentences[j].TokenEnd
			var selected []Token
			for _, t := range tokens {
				if t.Position >= start && t.Position <= end {
					selected = append(selected, t)
				}
			}
			if len(selected) == 0 {
				continue
			}
			timed := 0
			eligible := 0
			startFound := false
			first, last := 0, 0
			for _, t := range selected {
				if t.POS == "PUNCT" || t.POS == "SPACE" {
					continue
				}
				eligible++
				if t.Timed {
					timed++
					if !startFound || t.StartMS < first {
						first = t.StartMS
						startFound = true
					}
					if t.EndMS > last {
						last = t.EndMS
					}
				}
			}
			hasAudio := eligible > 0 && float64(timed)/float64(eligible) >= 0.8 && last > first
			duration := float64(len(selected)) * 0.42
			if hasAudio {
				duration = float64(last-first) / 1000
			}
			if duration < 12 || duration > 35 {
				continue
			}
			score := 0
			saved, inspected, near, unknown, known := 0, 0, 0, 0, 0
			for _, t := range selected {
				if !content(t.POS) {
					continue
				}
				if t.Saved {
					if saved < 2 {
						score += 5
						saved++
					}
					known++
				} else if t.Inspected {
					if inspected < 2 {
						score += 4
						inspected++
					}
					known++
				} else if boundaryRank > 0 && t.Rank > 0 {
					known++
					if math.Abs(float64(t.Rank-boundaryRank))/float64(boundaryRank) < 0.25 && near < 3 {
						score++
						near++
					} else if t.Rank > boundaryRank {
						unknown++
					}
				}
			}
			if known >= 6 && float64(unknown)/float64(known) > 1.0/3 {
				continue
			}
			if unknown > 3 {
				score -= 3 * (unknown - 3)
			}
			if duration >= 15 && duration <= 30 {
				score += 2
			}
			if !hasAudio {
				first, last = 0, 0
			}
			excerptStart := clamp(int(sentences[i].Start), len(runes))
			excerptEnd := clamp(int(sentences[j].End), len(runes))
			if excerptStart >= excerptEnd {
				continue
			}
			excerpt := strings.TrimSpace(string(runes[excerptStart:excerptEnd]))
			if excerpt == "" {
				continue
			}
			translations := make([]string, 0, j-i+1)
			for k := i; k <= j; k++ {
				if sentences[k].Translation != "" {
					translations = append(translations, sentences[k].Translation)
				}
			}
			out = append(out, Candidate{start, end, first, last, excerpt, strings.Join(translations, " "), hasAudio, score})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].TokenStart < out[j].TokenStart
	})
	return out
}
func clamp(n, max int) int {
	if n < 0 {
		return 0
	}
	if n > max {
		return max
	}
	return n
}

// Excerpt count scales with the video: about one per excerptSpanSeconds,
// never fewer than minExcerpts or more than maxExcerpts.
const (
	excerptSpanSeconds = 180
	minExcerpts        = 3
	maxExcerpts        = 12
	// estimatedSecondsPerToken is the duration guess for a video with no audio
	// timings, matching Candidates' word-count estimate.
	estimatedSecondsPerToken = 0.42
)

// ExcerptCount is how many excerpts a video of the given length gets.
func ExcerptCount(durationSeconds float64) int {
	n := int(math.Round(durationSeconds / excerptSpanSeconds))
	if n < minExcerpts {
		return minExcerpts
	}
	if n > maxExcerpts {
		return maxExcerpts
	}
	return n
}

// TextDuration is the video's length in seconds: the last timed token's end,
// or a word-count estimate when nothing is timed.
func TextDuration(tokens []Token) float64 {
	last := 0
	for _, t := range tokens {
		if t.Timed && t.EndMS > last {
			last = t.EndMS
		}
	}
	if last > 0 {
		return float64(last) / 1000
	}
	return float64(len(tokens)) * estimatedSecondsPerToken
}

func overlaps(a, b Candidate) bool {
	return a.TokenStart <= b.TokenEnd && b.TokenStart <= a.TokenEnd
}

// ChooseExcerpts picks a video's frozen excerpt plan, in video order.
//
// pinned are ranges the learner has already practised, newest first; they are
// always kept (an older one overlapping a newer one is dropped, as the UI
// already treats it as the same passage) and count toward target. The rest is
// filled greedily from candidates, which arrive best score first: no token
// overlap with anything chosen, and audio excerpts kept a minimum distance
// apart so the plan spreads across the video.
func ChooseExcerpts(candidates, pinned []Candidate, target int) []Candidate {
	var chosen []Candidate
	for _, p := range pinned {
		clash := false
		for _, c := range chosen {
			if overlaps(c, p) {
				clash = true
				break
			}
		}
		if !clash {
			chosen = append(chosen, p)
		}
	}
	gap := 45000
	longest := 0
	for _, c := range candidates {
		if c.EndMS > longest {
			longest = c.EndMS
		}
	}
	if longest < 120000 {
		gap = 10000
	}
	free := func(c Candidate, spaced bool) bool {
		for _, s := range chosen {
			if overlaps(c, s) {
				return false
			}
			if spaced && c.HasAudio && s.HasAudio && abs(c.StartMS-s.StartMS) < gap {
				return false
			}
		}
		return true
	}
	for _, c := range candidates {
		if len(chosen) >= target {
			break
		}
		if free(c, true) {
			chosen = append(chosen, c)
		}
	}
	// Short sources may have no distant second candidate. Relax distance while
	// retaining distinct token ranges.
	limit := min(minExcerpts, target)
	if len(chosen) < 2 {
		for _, c := range candidates {
			if len(chosen) >= limit {
				break
			}
			if free(c, false) {
				chosen = append(chosen, c)
			}
		}
	}
	sort.SliceStable(chosen, func(i, j int) bool { return chosen[i].TokenStart < chosen[j].TokenStart })
	return chosen
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
