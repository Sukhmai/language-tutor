package text

import (
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
)

// alignTranscriptWords is intentionally conservative: it only emits an
// alignment for matching lexical tokens. Punctuation has no acoustic span and
// unmatched words fall back to a containing transcript turn in a later UI.
func alignTranscriptWords(tokens []*db.TextToken, words []*db.AudioTranscriptWord) []tokenAudioTiming {
	result := make([]tokenAudioTiming, 0, len(tokens))
	wordIndex := 0
	for _, token := range tokens {
		needle := normalizedSpoken(token.Surface)
		if needle == "" {
			continue
		}
		match := -1
		for i := wordIndex; i < len(words) && i < wordIndex+8; i++ {
			if normalizedSpoken(words[i].Surface) == needle {
				match = i
				break
			}
		}
		if match < 0 {
			continue
		}
		word := words[match]
		result = append(result, tokenAudioTiming{
			TokenID: token.ID, StartMillis: word.StartMillis, EndMillis: word.EndMillis, Confidence: word.Confidence,
		})
		wordIndex = match + 1
	}
	return result
}

type tokenAudioTiming struct {
	TokenID     pgtype.UUID
	StartMillis int32
	EndMillis   int32
	Confidence  float64
}

func normalizedSpoken(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '\'' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
