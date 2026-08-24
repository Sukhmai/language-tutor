package text

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// TranslateToken is the subset of a text_tokens row the translator needs:
// just enough to identify the token to the model and to report its
// translation back against the token's real position, not its index in
// whatever (possibly filtered) slice it's passed in -- HandleTranslate only
// sends the ambiguous subset of a text's tokens, so position can't be
// inferred from slice order the way it could when every token was sent.
type TranslateToken struct {
	Position int32
	Surface  string
	Lemma    string
	Pos      string
	Senses   []DictionarySense
}

// DictionarySense is one canonical sense offered to the contextual resolver.
// Rank is scoped to the token's (lemma, POS) group and is stable in the
// seeded dictionary; the database id never needs to leave the worker.
type DictionarySense struct {
	Rank        int32  `json:"rank"`
	Translation string `json:"translation"`
}

// TranslatorClient produces a contextual translation for each token given,
// using the full text for context. The returned map is keyed by each
// token's Position; a missing key means no translation was produced for
// that token (e.g. the response was partial).
type TranslatorClient interface {
	Translate(ctx context.Context, content string, tokens []TranslateToken, sourceLang, targetLang string) (map[int32]TokenTranslation, error)
}

// TokenTranslation is a single token's contextual gloss plus any short
// alternate senses worth surfacing to the learner.
type TokenTranslation struct {
	Primary   string
	Alts      []string
	SenseRank int32 // 0 means the occurrence could not be safely grounded
}

type anthropicTranslatorClient struct {
	client anthropic.Client
	model  anthropic.Model
}

// NewAnthropicTranslatorClient creates a TranslatorClient backed by the
// Anthropic API (Claude Haiku by default), mirroring segmenter_client.go's
// client setup. No in-call retry -- HandleTranslate returns errors to Asynq
// for retry until its last attempt, matching how the segmenter/chat clients
// rely on Asynq/the caller rather than retrying inside the client.
func NewAnthropicTranslatorClient(apiKey, model string) TranslatorClient {
	client := anthropic.NewClient(option.WithAPIKey(apiKey))
	return &anthropicTranslatorClient{client: client, model: anthropic.Model(model)}
}

// translateTokenRequest is the compact per-token payload sent to the model.
type translateTokenRequest struct {
	I       int32             `json:"i"`
	Surface string            `json:"surface"`
	Lemma   string            `json:"lemma"`
	Pos     string            `json:"pos"`
	Senses  []DictionarySense `json:"senses,omitempty"`
}

// translateTokenResponse is one entry of the JSON array the model is asked
// to return.
type translateTokenResponse struct {
	I           int32    `json:"i"`
	Translation string   `json:"translation"`
	Alts        []string `json:"alts"`
	SenseRank   int32    `json:"sense_rank"`
}

const translateSystemPrompt = `You are translating individual words from a %s sentence into %s, using the full sentence for context to pick the correct sense.

For each token given (identified by its index i), return its contextual translation as it functions in this specific sentence -- not a generic dictionary entry. When "senses" is present, choose the one dictionary sense rank that matches this occurrence; use 0 only when none is a safe match. If the word has other common senses in different contexts, include up to 2 short alternates in "alts"; omit "alts" or leave it empty if there are none.

Respond with only a JSON array, one entry per input token in the same order, each shaped exactly like {"i": <int>, "translation": "<string>", "sense_rank": <int>, "alts": [<string>, ...]}. No preamble, no explanation, no markdown code fence -- output must start with '[' and be valid JSON.`

// translateChunkSize caps how many tokens go into a single Translate call.
// HandleTranslate only ever sends already-ambiguous tokens here, so this is
// a defensive ceiling rather than the normal case -- but a text unusually
// dense with polysemous words can produce a response that truncates against
// MaxTokens. Keep the batch comfortably below that ceiling: each entry may
// include a primary gloss plus alternates, and JSON punctuation consumes
// output tokens too.
const translateChunkSize = 50

func (c *anthropicTranslatorClient) Translate(ctx context.Context, content string, tokens []TranslateToken, sourceLang, targetLang string) (map[int32]TokenTranslation, error) {
	filtered := make([]TranslateToken, 0, len(tokens))
	for _, tok := range tokens {
		if tok.Pos == "PUNCT" || tok.Pos == "SYM" || tok.Pos == "X" || tok.Surface == "" {
			continue
		}
		filtered = append(filtered, tok)
	}
	if len(filtered) == 0 {
		return map[int32]TokenTranslation{}, nil
	}

	// One failing chunk must not discard the chunks that succeeded. Each
	// chunk is an independent call over a disjoint token set, so a failure
	// costs only its own tokens -- those keep their dictionary fallback,
	// exactly as if they had never been ambiguous. Returning an error here
	// instead would throw away every other chunk's work and, because the
	// caller retries the whole text, re-pay for all of them on each attempt.
	result := make(map[int32]TokenTranslation, len(filtered))
	var chunks, failed int
	var lastErr error
	for start := 0; start < len(filtered); start += translateChunkSize {
		end := min(start+translateChunkSize, len(filtered))
		chunks++
		chunk, err := c.translateChunk(ctx, content, filtered[start:end], sourceLang, targetLang)
		if err != nil {
			failed++
			lastErr = err
			slog.Error("translator: chunk failed, continuing with the rest",
				"chunk_start", start, "chunk_size", end-start, "err", err)
			continue
		}
		for pos, tr := range chunk {
			result[pos] = tr
		}
	}
	// Every chunk failing is a real outage (auth, quota, the API being
	// down), not one bad batch -- surface it so the job's retry budget and
	// its final degrade-to-dictionary path still apply.
	if failed == chunks {
		return nil, fmt.Errorf("translator: all %d chunk(s) failed, last error: %w", chunks, lastErr)
	}
	return result, nil
}

// translateChunk sends one bounded batch of tokens in a single Anthropic
// call. content is the full text (sent on every chunk) so the model always
// has complete sentence context to disambiguate from, even though tokens
// itself may be a small subset of the text's total tokens.
func (c *anthropicTranslatorClient) translateChunk(ctx context.Context, content string, tokens []TranslateToken, sourceLang, targetLang string) (map[int32]TokenTranslation, error) {
	reqTokens := make([]translateTokenRequest, len(tokens))
	for i, tok := range tokens {
		reqTokens[i] = translateTokenRequest{
			I:       tok.Position,
			Surface: tok.Surface,
			Lemma:   tok.Lemma,
			Pos:     tok.Pos,
			Senses:  tok.Senses,
		}
	}

	tokensJSON, err := json.Marshal(reqTokens)
	if err != nil {
		return nil, fmt.Errorf("translator: marshal tokens: %w", err)
	}

	userMsg := fmt.Sprintf("Sentence: %q\n\nTokens:\n%s", content, string(tokensJSON))

	resp, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     c.model,
		MaxTokens: 4096,
		// This is a constrained data-extraction call. Lower temperature makes
		// malformed JSON less likely without changing the dictionary-backed
		// fallback used when a chunk still fails.
		Temperature: anthropic.Float(0),
		System:      []anthropic.TextBlockParam{{Text: fmt.Sprintf(translateSystemPrompt, sourceLang, targetLang)}},
		Messages:    []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(userMsg))},
	})
	if err != nil {
		return nil, fmt.Errorf("translator: anthropic messages.new: %w", err)
	}

	var text strings.Builder
	for _, block := range resp.Content {
		if b := block.AsText(); b.Text != "" {
			text.WriteString(b.Text)
		}
	}

	responseText := strings.TrimSpace(stripCodeFence(text.String()))
	if responseText == "" {
		return nil, fmt.Errorf(
			"translator: empty response (stop_reason=%s, input_tokens=%d, output_tokens=%d)",
			resp.StopReason,
			resp.Usage.InputTokens,
			resp.Usage.OutputTokens,
		)
	}

	var entries []translateTokenResponse
	if err := json.Unmarshal([]byte(responseText), &entries); err != nil {
		return nil, fmt.Errorf(
			"translator: unmarshal response (stop_reason=%s, input_tokens=%d, output_tokens=%d, response_chars=%d): %w",
			resp.StopReason,
			resp.Usage.InputTokens,
			resp.Usage.OutputTokens,
			len(responseText),
			err,
		)
	}

	expected := make(map[int32]struct{}, len(tokens))
	for _, tok := range tokens {
		expected[tok.Position] = struct{}{}
	}
	seen := make(map[int32]struct{}, len(entries))
	result := make(map[int32]TokenTranslation, len(entries))
	for _, e := range entries {
		if _, ok := expected[e.I]; !ok {
			return nil, fmt.Errorf("translator: response contains unexpected token index %d", e.I)
		}
		if _, duplicate := seen[e.I]; duplicate {
			return nil, fmt.Errorf("translator: response contains duplicate token index %d", e.I)
		}
		seen[e.I] = struct{}{}
		result[e.I] = TokenTranslation{Primary: e.Translation, Alts: e.Alts, SenseRank: e.SenseRank}
	}
	// A model that simply omits a token is answered with a partial result,
	// not an error. Temperature is 0, so the omission is deterministic and
	// retrying produces the identical short response -- erroring here burns
	// the whole retry budget and then discards the translations that did
	// come back. The caller already treats an absent position as "no
	// translation" (HandleTranslate skips tokens missing from the map), so
	// those tokens degrade to their dictionary fallback while every other
	// token in the batch keeps its contextual sense.
	if len(result) != len(expected) {
		slog.Warn("translator: partial response, missing tokens keep their dictionary fallback",
			"returned", len(result), "expected", len(expected))
	}
	return result, nil
}

// stripCodeFence removes a wrapping ``` / ```json markdown code fence, if
// present. The system prompt asks for bare JSON, but the model doesn't
// reliably comply -- this is defensive cleanup rather than a validation
// step, since a fenced response is still valid JSON once unwrapped.
func stripCodeFence(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "```") {
		return text
	}
	text = strings.TrimPrefix(text, "```")
	// Whatever's left on the fence's opening line -- a language tag like
	// "json", or nothing -- isn't part of the JSON body.
	if nl := strings.IndexByte(text, '\n'); nl != -1 {
		text = text[nl+1:]
	}
	text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	return strings.TrimSpace(text)
}
