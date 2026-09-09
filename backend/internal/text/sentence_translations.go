package text

import (
	"fmt"
	"strings"

	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/vocab"
)

// sentenceSpan is the worker-owned alignment between one source sentence and
// the analyzed token stream. Translation is filled after the model returns;
// the source boundaries themselves never depend on model output.
type sentenceSpan struct {
	Position    int32  `json:"position"`
	SourceStart int32  `json:"source_start_offset"`
	SourceEnd   int32  `json:"source_end_offset"`
	TokenStart  int32  `json:"token_start"`
	TokenEnd    int32  `json:"token_end"`
	SourceText  string `json:"source_text"`
	Translation string `json:"translation"`
}

// buildSentenceSpans uses the same deterministic boundary rules as saved-word
// snippets. Walking analyzed word tokens (and de-duplicating their containing
// sentence) guarantees that every span also has a usable token-position range
// for selection intersection.
func buildSentenceSpans(content string, tokens []*db.TextToken) []sentenceSpan {
	runes := []rune(content)
	seen := make(map[string]struct{})
	spans := make([]sentenceSpan, 0)
	tokenCursor := 0

	for _, token := range tokens {
		if !needsTranslation(token.Pos) || strings.TrimSpace(token.Surface) == "" {
			continue
		}
		start, end := vocab.SentenceBounds(content, token.StartOffset, token.EndOffset)
		if start < 0 || end <= start || int(end) > len(runes) {
			continue
		}
		key := fmt.Sprintf("%d:%d", start, end)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}

		for tokenCursor < len(tokens) && tokens[tokenCursor].EndOffset <= start {
			tokenCursor++
		}
		rangeEnd := tokenCursor
		for rangeEnd < len(tokens) && tokens[rangeEnd].StartOffset < end {
			rangeEnd++
		}
		if rangeEnd == tokenCursor {
			continue
		}

		spans = append(spans, sentenceSpan{
			Position:    int32(len(spans)),
			SourceStart: start,
			SourceEnd:   end,
			TokenStart:  tokens[tokenCursor].Position,
			TokenEnd:    tokens[rangeEnd-1].Position,
			SourceText:  string(runes[start:end]),
		})
		tokenCursor = rangeEnd
	}
	return spans
}

func sentenceTranslationInputs(spans []sentenceSpan) []TranslateSentence {
	inputs := make([]TranslateSentence, len(spans))
	for i, span := range spans {
		inputs[i] = TranslateSentence{Position: span.Position, Source: span.SourceText}
	}
	return inputs
}

func applySentenceTranslations(spans []sentenceSpan, translations map[int32]string) []sentenceSpan {
	translated := make([]sentenceSpan, 0, len(spans))
	for _, span := range spans {
		translation := strings.TrimSpace(translations[span.Position])
		if translation == "" {
			continue
		}
		span.Translation = translation
		translated = append(translated, span)
	}
	return translated
}
