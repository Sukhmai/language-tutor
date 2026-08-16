package chat

import (
	"context"
	"fmt"

	"google.golang.org/genai"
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

type geminiChatClient struct {
	client *genai.Client
	model  string
}

// NewGeminiChatClient creates a ChatClient backed by the Gemini API (AI
// Studio), the same backend and construction pattern as
// internal/text.NewGeminiTranslatorClient -- called directly, not via
// OpenRouter or Vertex AI, see CLAUDE.md for why.
func NewGeminiChatClient(ctx context.Context, apiKey, model string) (ChatClient, error) {
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  apiKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return nil, fmt.Errorf("chat: new gemini client: %w", err)
	}
	return &geminiChatClient{client: client, model: model}, nil
}

func (c *geminiChatClient) Reply(ctx context.Context, systemPrompt string, history []Turn, userMessage string) (string, error) {
	contents := make([]*genai.Content, 0, len(history)+1)
	for _, turn := range history {
		role := genai.RoleUser
		if turn.Role == "assistant" {
			role = genai.RoleModel
		}
		contents = append(contents, genai.NewContentFromText(turn.Content, genai.Role(role)))
	}
	contents = append(contents, genai.NewContentFromText(userMessage, genai.RoleUser))

	resp, err := c.client.Models.GenerateContent(ctx, c.model, contents, &genai.GenerateContentConfig{
		SystemInstruction: genai.NewContentFromText(systemPrompt, genai.RoleUser),
	})
	if err != nil {
		return "", fmt.Errorf("chat: generate content: %w", err)
	}

	return resp.Text(), nil
}
