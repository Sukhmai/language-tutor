package text

import (
	"context"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// TranscriptSegmenter reinserts paragraph breaks and punctuation into a raw
// YouTube auto-caption transcript, which arrives as one unpunctuated run of
// text. Timestamp gaps between caption events turn out not to be a reliable
// proxy for this (fast multi-speaker dialogue has little to no gap between
// events), so this is done with an LLM instead.
type TranscriptSegmenter interface {
	Segment(ctx context.Context, transcript, language string) (string, error)
}

type anthropicSegmenterClient struct {
	client anthropic.Client
	model  anthropic.Model
}

// NewAnthropicSegmenterClient creates a TranscriptSegmenter backed by the
// Anthropic API, mirroring the other text-enrichment clients' setup.
func NewAnthropicSegmenterClient(apiKey, model string) TranscriptSegmenter {
	client := anthropic.NewClient(option.WithAPIKey(apiKey))
	return &anthropicSegmenterClient{client: client, model: anthropic.Model(model)}
}

const segmenterSystemPrompt = `You reformat raw, unpunctuated YouTube auto-caption transcripts into readable text. The input is %s speech with no punctuation and no paragraph breaks, often dialogue between multiple speakers.

Rewrite it by inserting punctuation (periods, commas, question marks) and paragraph breaks (a blank line between paragraphs) at natural sentence and speaker-turn boundaries. Every word must be preserved exactly as given, in the same order -- do not translate, summarize, paraphrase, correct grammar, or add/remove words. Output only the reformatted text, nothing else (no preamble, no explanation).`

func (c *anthropicSegmenterClient) Segment(ctx context.Context, transcript, language string) (string, error) {
	resp, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     c.model,
		MaxTokens: 8192,
		System:    []anthropic.TextBlockParam{{Text: fmt.Sprintf(segmenterSystemPrompt, language)}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(transcript))},
	})
	if err != nil {
		return "", fmt.Errorf("segmenter: anthropic messages.new: %w", err)
	}

	var out strings.Builder
	for _, block := range resp.Content {
		if text := block.AsText(); text.Text != "" {
			out.WriteString(text.Text)
		}
	}
	if out.Len() == 0 {
		return "", fmt.Errorf("segmenter: empty response")
	}
	return out.String(), nil
}
