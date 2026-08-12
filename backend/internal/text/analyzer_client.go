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
