package text

import (
	"context"
	"fmt"
	"strings"
	"unicode"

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
	// Chunks is the validated alignment; nil when the model's output was
	// missing or broke a rule, in which case readers show the whole sentence.
	Chunks []translationChunk `json:"chunks"`

	// words feed the aligner and the validator; they never reach the database.
	words []TranslateSentenceWord
}

// translationChunk is one aligned meaning unit as persisted: inclusive
// token.position range in the source, half-open codepoint range in the
// translation.
type translationChunk struct {
	TokenStart  int32 `json:"token_start"`
	TokenEnd    int32 `json:"token_end"`
	TargetStart int32 `json:"target_start"`
	TargetEnd   int32 `json:"target_end"`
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

		var words []TranslateSentenceWord
		for _, token := range tokens[tokenCursor:rangeEnd] {
			if needsTranslation(token.Pos) && strings.TrimSpace(token.Surface) != "" {
				words = append(words, TranslateSentenceWord{Position: token.Position, Surface: token.Surface})
			}
		}

		spans = append(spans, sentenceSpan{
			Position:    int32(len(spans)),
			SourceStart: start,
			SourceEnd:   end,
			TokenStart:  tokens[tokenCursor].Position,
			TokenEnd:    tokens[rangeEnd-1].Position,
			SourceText:  string(runes[start:end]),
			words:       words,
		})
		tokenCursor = rangeEnd
	}
	return spans
}

func sentenceTranslationInputs(spans []sentenceSpan) []TranslateSentence {
	inputs := make([]TranslateSentence, len(spans))
	for i, span := range spans {
		inputs[i] = TranslateSentence{Position: span.Position, Source: span.SourceText, Words: span.words}
	}
	return inputs
}

func applySentenceTranslations(spans []sentenceSpan, results map[int32]SentenceResult) []sentenceSpan {
	translated := make([]sentenceSpan, 0, len(spans))
	for _, span := range spans {
		result := results[span.Position]
		translation := strings.TrimSpace(result.Translation)
		if translation == "" {
			continue
		}
		span.Translation = translation
		span.Chunks = alignChunks(span.words, translation, result.Chunks)
		translated = append(translated, span)
	}
	return translated
}

// alignChunks resolves the model's proposed chunks to persisted offsets, or
// returns nil if any rule is broken. All-or-nothing is deliberate: a partly
// aligned sentence would leave some selected words with no row in the card,
// which reads as a bug, whereas no alignment cleanly falls back to the whole
// translation.
//
// Rules: chunks follow source order, are contiguous, and cover every word
// token exactly once; each target is a non-empty substring of the translation
// and targets do not overlap (their order is free, so reordering is fine).
// Targets are located by text rather than trusted offsets because models
// count codepoints unreliably. A repeated phrase ("the") resolves to the first
// free occurrence at or after the previous chunk's end, then to any free one.
func alignChunks(words []TranslateSentenceWord, translation string, raw []RawChunk) []translationChunk {
	if len(words) == 0 || len(raw) == 0 {
		return nil
	}
	index := make(map[int32]int, len(words))
	for i, word := range words {
		index[word.Position] = i
	}

	haystack := foldRunes([]rune(translation))
	claimed := make([]bool, len(haystack))
	chunks := make([]translationChunk, 0, len(raw))
	nextWord := 0
	cursor := 0
	for _, chunk := range raw {
		from, okFrom := index[chunk.TokenStart]
		to, okTo := index[chunk.TokenEnd]
		if !okFrom || !okTo || from != nextWord || to < from {
			return nil
		}
		nextWord = to + 1

		needle := foldRunes([]rune(strings.TrimSpace(chunk.Target)))
		if len(needle) == 0 {
			return nil
		}
		at := findFree(haystack, claimed, needle, cursor)
		if at < 0 {
			at = findFree(haystack, claimed, needle, 0)
		}
		if at < 0 {
			return nil
		}
		for i := at; i < at+len(needle); i++ {
			claimed[i] = true
		}
		cursor = at + len(needle)
		chunks = append(chunks, translationChunk{
			TokenStart:  chunk.TokenStart,
			TokenEnd:    chunk.TokenEnd,
			TargetStart: int32(at),
			TargetEnd:   int32(at + len(needle)),
		})
	}
	if nextWord != len(words) {
		return nil
	}
	return chunks
}

// foldRunes lower-cases rune by rune so the result keeps the input's length
// and offsets stay valid in the original translation.
func foldRunes(runes []rune) []rune {
	folded := make([]rune, len(runes))
	for i, r := range runes {
		folded[i] = unicode.ToLower(r)
	}
	return folded
}

// findFree returns the first index >= from where needle occurs in haystack
// without touching an already-claimed rune, or -1.
func findFree(haystack []rune, claimed []bool, needle []rune, from int) int {
search:
	for at := from; at+len(needle) <= len(haystack); at++ {
		for i, r := range needle {
			if haystack[at+i] != r || claimed[at+i] {
				continue search
			}
		}
		return at
	}
	return -1
}

// AlignedTranslation is a sentence's translation with its validated chunks.
type AlignedTranslation struct {
	Translation string
	Chunks      []translationChunk
}

// AlignSentences asks the model to translate and align the given sentences and
// returns only those whose alignment passed alignChunks, keyed by position.
// It exists for offline backfills (see db/seed/backfill_welcome_chunks) that
// need the pipeline's prompt and validator without a texts row.
func AlignSentences(ctx context.Context, tr TranslatorClient, sentences []TranslateSentence, sourceLang, targetLang string) (map[int32]AlignedTranslation, error) {
	results, err := tr.TranslateSentences(ctx, sentences, sourceLang, targetLang)
	if err != nil {
		return nil, err
	}
	out := make(map[int32]AlignedTranslation, len(sentences))
	for _, s := range sentences {
		translation := strings.TrimSpace(results[s.Position].Translation)
		if translation == "" {
			continue
		}
		if chunks := alignChunks(s.Words, translation, results[s.Position].Chunks); chunks != nil {
			out[s.Position] = AlignedTranslation{Translation: translation, Chunks: chunks}
		}
	}
	return out, nil
}
