package text

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
	"google.golang.org/genai"
)

// translateRetries and translateRetryBaseDelay bound the backoff applied to
// the Gemini call below. Gemini's API returns transient 503 "high demand"
// errors often enough in practice that a bare, unretried call regularly
// fails; this is a best-effort mitigation, not a guarantee -- the caller
// (worker.go's processTranslate) already treats a final failure here as
// non-fatal and proceeds without translations.
const (
	translateRetries        = 3
	translateRetryBaseDelay = 500 * time.Millisecond
)

// TranslatorClient produces a contextual translation for each token in a
// text, given the full text for context. The returned map is keyed by the
// token's index into the tokens slice passed to Translate; a missing key
// means no translation was produced for that token (e.g. it was skipped as
// punctuation, or the response was partial).
type TranslatorClient interface {
	Translate(ctx context.Context, content string, tokens []*analyzerv1.AnalyzerToken, sourceLang, targetLang string) (map[int32]TokenTranslation, error)
}

// TokenTranslation is a single token's contextual gloss plus any short
// alternate senses worth surfacing to the learner.
type TokenTranslation struct {
	Primary string
	Alts    []string
}

type geminiTranslatorClient struct {
	client *genai.Client
	model  string
}

// NewGeminiTranslatorClient creates a TranslatorClient backed by the Gemini
// API (AI Studio), called directly -- not via OpenRouter or Vertex AI, see
// CLAUDE.md for why.
func NewGeminiTranslatorClient(ctx context.Context, apiKey, model string) (TranslatorClient, error) {
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  apiKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return nil, fmt.Errorf("translator: new gemini client: %w", err)
	}
	return &geminiTranslatorClient{client: client, model: model}, nil
}

// translateTokenRequest is the compact per-token payload sent to the model.
type translateTokenRequest struct {
	I       int32  `json:"i"`
	Surface string `json:"surface"`
	Lemma   string `json:"lemma"`
	Pos     string `json:"pos"`
}

// translateTokenResponse is one entry of the structured JSON array the
// model is asked to return.
type translateTokenResponse struct {
	I           int32    `json:"i"`
	Translation string   `json:"translation"`
	Alts        []string `json:"alts"`
}

var responseSchema = &genai.Schema{
	Type: genai.TypeArray,
	Items: &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"i":           {Type: genai.TypeInteger},
			"translation": {Type: genai.TypeString},
			"alts": {
				Type:  genai.TypeArray,
				Items: &genai.Schema{Type: genai.TypeString},
			},
		},
		Required: []string{"i", "translation"},
	},
}

func (c *geminiTranslatorClient) Translate(ctx context.Context, content string, tokens []*analyzerv1.AnalyzerToken, sourceLang, targetLang string) (map[int32]TokenTranslation, error) {
	reqTokens := make([]translateTokenRequest, 0, len(tokens))
	for i, tok := range tokens {
		if tok.Pos == "PUNCT" || tok.Pos == "SYM" || tok.Pos == "X" || tok.Surface == "" {
			continue
		}
		reqTokens = append(reqTokens, translateTokenRequest{
			I:       int32(i),
			Surface: tok.Surface,
			Lemma:   tok.Lemma,
			Pos:     tok.Pos,
		})
	}
	if len(reqTokens) == 0 {
		return map[int32]TokenTranslation{}, nil
	}

	tokensJSON, err := json.Marshal(reqTokens)
	if err != nil {
		return nil, fmt.Errorf("translator: marshal tokens: %w", err)
	}

	prompt := fmt.Sprintf(`You are translating individual words from a %s sentence into %s, using the full sentence for context to pick the correct sense.

Sentence: %q

For each token below (identified by its index i), return its contextual translation as it functions in this specific sentence -- not a generic dictionary entry. If the word has other common senses in different contexts, list up to 2 short alternates in "alts"; omit "alts" or leave it empty if there are none.

Tokens:
%s

Return one entry per index, in the same order.`, sourceLang, targetLang, content, string(tokensJSON))

	resp, err := c.generateWithRetry(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("translator: generate content: %w", err)
	}

	var entries []translateTokenResponse
	if err := json.Unmarshal([]byte(resp.Text()), &entries); err != nil {
		return nil, fmt.Errorf("translator: unmarshal response: %w", err)
	}

	result := make(map[int32]TokenTranslation, len(entries))
	for _, e := range entries {
		result[e.I] = TokenTranslation{Primary: e.Translation, Alts: e.Alts}
	}
	return result, nil
}

// generateWithRetry retries transient Gemini failures (e.g. 503 "high
// demand") with exponential backoff. It gives up immediately if ctx is
// cancelled, and returns the last error if all attempts are exhausted.
func (c *geminiTranslatorClient) generateWithRetry(ctx context.Context, prompt string) (*genai.GenerateContentResponse, error) {
	var lastErr error
	for attempt := range translateRetries {
		if attempt > 0 {
			delay := translateRetryBaseDelay * time.Duration(1<<(attempt-1))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}

		resp, err := c.client.Models.GenerateContent(ctx, c.model, genai.Text(prompt), &genai.GenerateContentConfig{
			ResponseMIMEType: "application/json",
			ResponseSchema:   responseSchema,
		})
		if err == nil {
			return resp, nil
		}
		lastErr = err
	}
	return nil, lastErr
}
