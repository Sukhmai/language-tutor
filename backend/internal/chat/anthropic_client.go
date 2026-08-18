package chat

import (
	"context"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// Turn is one prior message in a chat session's history, used to give the
// model multi-turn context. Role is "user" or "assistant".
type Turn struct {
	Role    string
	Content string
}

// ChatClient produces the next assistant reply for a chat session, given a
// system prompt (see prompt.go), the prior turns, and the user's new
// message.
type ChatClient interface {
	Reply(ctx context.Context, systemPrompt string, history []Turn, userMessage string) (string, error)
}

type anthropicChatClient struct {
	client anthropic.Client
	model  anthropic.Model
}

// NewAnthropicChatClient creates a ChatClient backed by the Anthropic API,
// called directly (Claude Haiku by default) -- primary chat client because
// SendMessage sits in a synchronous request path where a slow/unavailable
// provider fails the user's request outright, unlike the background-job
// translator/segmenter clients, which let Asynq retry instead.
func NewAnthropicChatClient(apiKey, model string) ChatClient {
	client := anthropic.NewClient(option.WithAPIKey(apiKey))
	return &anthropicChatClient{client: client, model: anthropic.Model(model)}
}

func (c *anthropicChatClient) Reply(ctx context.Context, systemPrompt string, history []Turn, userMessage string) (string, error) {
	messages := make([]anthropic.MessageParam, 0, len(history)+1)
	for _, turn := range history {
		if turn.Role == "assistant" {
			messages = append(messages, anthropic.NewAssistantMessage(anthropic.NewTextBlock(turn.Content)))
		} else {
			messages = append(messages, anthropic.NewUserMessage(anthropic.NewTextBlock(turn.Content)))
		}
	}
	messages = append(messages, anthropic.NewUserMessage(anthropic.NewTextBlock(userMessage)))

	resp, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     c.model,
		MaxTokens: 1024,
		System:    []anthropic.TextBlockParam{{Text: systemPrompt}},
		Messages:  messages,
	})
	if err != nil {
		return "", fmt.Errorf("chat: anthropic messages.new: %w", err)
	}

	var out strings.Builder
	for _, block := range resp.Content {
		if text := block.AsText(); text.Text != "" {
			out.WriteString(text.Text)
		}
	}
	return out.String(), nil
}
