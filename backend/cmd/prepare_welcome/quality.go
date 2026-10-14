package main

import (
	"fmt"
	"strings"

	"github.com/sukhmai/language-tutor/internal/db"
)

// A derived lesson is only installed when its glosses look like translations.
// The failure modes seen in practice: the model echoes the English word back,
// or returns nothing for a token. Roughly 7% of a lesson is legitimately
// identical in these languages (video, menu, in, Name), so the limit sits above that.
const (
	maxUntranslatedShare = 0.10
	maxEmptyShare        = 0.02
)

// glossQuality summarises a draft's glosses over its content words. Names,
// numbers and symbols are excluded because they legitimately stay unchanged.
type glossQuality struct {
	content, empty, untranslated int
	examples                     []string
}

func assessGlosses(tokens []*db.TextToken) glossQuality {
	var q glossQuality
	for _, t := range tokens {
		switch t.Pos {
		case "PUNCT", "PROPN", "NUM", "SYM", "X", "SPACE":
			continue
		}
		q.content++
		gloss := strings.ToLower(strings.TrimSpace(t.Translation))
		switch {
		case gloss == "" || gloss == "…":
			q.empty++
		case gloss == strings.ToLower(t.Surface) || gloss == strings.ToLower(t.Lemma):
			q.untranslated++
			if len(q.examples) < 8 {
				q.examples = append(q.examples, t.Surface)
			}
		}
	}
	return q
}

func (q glossQuality) share(n int) float64 {
	if q.content == 0 {
		return 0
	}
	return float64(n) / float64(q.content)
}

func (q glossQuality) String() string {
	return fmt.Sprintf("gloss quality: %d content words, %d empty (%.1f%%), %d untranslated (%.1f%%) %v",
		q.content, q.empty, 100*q.share(q.empty), q.untranslated, 100*q.share(q.untranslated), q.examples)
}

func (q glossQuality) Err() error {
	if q.content == 0 {
		return fmt.Errorf("no content words")
	}
	if q.share(q.untranslated) > maxUntranslatedShare {
		return fmt.Errorf("%.1f%% of words are still untranslated (max %.0f%%)", 100*q.share(q.untranslated), 100*maxUntranslatedShare)
	}
	if q.share(q.empty) > maxEmptyShare {
		return fmt.Errorf("%.1f%% of words have no gloss (max %.0f%%)", 100*q.share(q.empty), 100*maxEmptyShare)
	}
	return nil
}
