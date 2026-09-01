package text

import (
	"context"
	"fmt"
	"net/http"

	"connectrpc.com/connect"
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
	"github.com/sukhmai/language-tutor/internal/gen/analyzer/v1/analyzerv1connect"
)

// AnalyzerClient talks to the Python analyzer service over the Connect
// protocol (not gRPC -- see CLAUDE.md for why).
type AnalyzerClient interface {
	Analyze(ctx context.Context, text, language string) (*analyzerv1.AnalyzeResponse, error)
	Embed(ctx context.Context, text string, mode analyzerv1.EmbedMode) ([]float32, error)
	// ScoreProsody compares a learner recording against native audio for the
	// same words and returns a 0..100 pitch-contour match. Best-effort from the
	// caller's side: a failure degrades the shadow result to rhythm + pace only.
	ScoreProsody(ctx context.Context, req *analyzerv1.ScoreProsodyRequest) (*analyzerv1.ScoreProsodyResponse, error)
}

type connectAnalyzerClient struct {
	client analyzerv1connect.AnalyzerServiceClient
}

func NewAnalyzerClient(baseURL string) AnalyzerClient {
	return &connectAnalyzerClient{
		client: analyzerv1connect.NewAnalyzerServiceClient(http.DefaultClient, baseURL),
	}
}

func (c *connectAnalyzerClient) Analyze(ctx context.Context, text, language string) (*analyzerv1.AnalyzeResponse, error) {
	resp, err := c.client.Analyze(ctx, connect.NewRequest(&analyzerv1.AnalyzeRequest{
		Text:     text,
		Language: language,
	}))
	if err != nil {
		return nil, fmt.Errorf("analyzer: analyze: %w", err)
	}
	return resp.Msg, nil
}

func (c *connectAnalyzerClient) Embed(ctx context.Context, text string, mode analyzerv1.EmbedMode) ([]float32, error) {
	resp, err := c.client.Embed(ctx, connect.NewRequest(&analyzerv1.EmbedRequest{
		Text: text,
		Mode: mode,
	}))
	if err != nil {
		return nil, fmt.Errorf("analyzer: embed: %w", err)
	}
	return resp.Msg.Embedding, nil
}

func (c *connectAnalyzerClient) ScoreProsody(ctx context.Context, req *analyzerv1.ScoreProsodyRequest) (*analyzerv1.ScoreProsodyResponse, error) {
	resp, err := c.client.ScoreProsody(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, fmt.Errorf("analyzer: score prosody: %w", err)
	}
	return resp.Msg, nil
}
