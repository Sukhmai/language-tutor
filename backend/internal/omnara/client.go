// Package omnara is a thin REST client for the Omnara managed durable-agent
// platform (Omnara Cloud, https://docs.omnara.com). It backs the "Ask a tutor"
// feature: one Omnara agent per phrase-ask conversation.
//
// Only three calls are needed: launch an agent seeded with an initial message,
// deliver a follow-up input, and stream the agent's event timeline back as raw
// Server-Sent Events. The org API token lives only in this process; it is never
// forwarded to the BFF or the browser.
//
// Request/response shapes are all defined in this file so a field-name change
// (the public docs are ambiguous on a few) is a one-file edit. The retry loop
// mirrors internal/text/pronunciation_client.go.
package omnara

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is Omnara Cloud. Self-hosted deployments serve the same
	// API under {origin}/api/v1.
	DefaultBaseURL = "https://api.omnara.com/v1"

	maxUnaryAttempts = 3
	unaryBodyLimit   = 1 << 20 // 1 MiB is plenty for a launch/input response
)

// ErrAgentNotFound is returned when Omnara reports the agent id is unknown
// (404) — for an ephemeral conversation this means it was archived or
// garbage-collected and the learner must re-select the phrase.
var ErrAgentNotFound = errors.New("omnara: agent not found")

// ErrUnavailable is returned for retryable upstream failures (503 /
// service_unavailable, network error) that outlived the retry budget.
var ErrUnavailable = errors.New("omnara: service unavailable")

// Config is the process-level Omnara wiring, read from OMNARA_* env vars in
// cmd/api/main.go.
type Config struct {
	BaseURL     string // defaults to DefaultBaseURL when empty
	Token       string // omnara_org_v1_… bearer token
	OrgID       string
	ProjectID   string
	AgentConfig string // acfg_… id of the tutor agent config
}

// Client talks to one Omnara org/project with one agent config.
type Client struct {
	baseURL     string
	token       string
	orgID       string
	projectID   string
	agentConfig string

	// http is used for the unary calls (launch, input). The streaming call
	// builds its own request with no client timeout — its lifetime is the
	// caller's context.
	http   *http.Client
	stream *http.Client
}

// New builds a Client. It does not validate connectivity.
func New(cfg Config) *Client {
	base := cfg.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	return &Client{
		baseURL:     strings.TrimRight(base, "/"),
		token:       cfg.Token,
		orgID:       cfg.OrgID,
		projectID:   cfg.ProjectID,
		agentConfig: cfg.AgentConfig,
		http:        &http.Client{Timeout: 30 * time.Second},
		stream:      &http.Client{},
	}
}

func (c *Client) agentsPath() string {
	return fmt.Sprintf("%s/orgs/%s/projects/%s/agents", c.baseURL, c.orgID, c.projectID)
}

// --- launch ---------------------------------------------------------------

type createAgentBody struct {
	Config  string `json:"config"`
	Name    string `json:"name"`
	Message string `json:"message"`
}

type createAgentResponse struct {
	// Omnara nests the agent under "agent"; tolerate a flat shape too.
	Agent *struct {
		ID string `json:"id"`
	} `json:"agent"`
	ID string `json:"id"`
}

func (r createAgentResponse) agentID() string {
	if r.Agent != nil && r.Agent.ID != "" {
		return r.Agent.ID
	}
	return r.ID
}

// CreateAgent launches one agent instance from the configured agent config,
// seeded with initialMessage as the first turn. It returns the new agent id.
func (c *Client) CreateAgent(ctx context.Context, initialMessage string) (string, error) {
	body, err := json.Marshal(createAgentBody{
		Config:  c.agentConfig,
		Name:    "phrase-ask",
		Message: initialMessage,
	})
	if err != nil {
		return "", fmt.Errorf("omnara: marshal launch body: %w", err)
	}

	raw, err := c.doWithRetry(ctx, http.MethodPost, c.agentsPath(), body)
	if err != nil {
		return "", err
	}

	var parsed createAgentResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("omnara: decode launch response: %w", err)
	}
	if parsed.agentID() == "" {
		return "", fmt.Errorf("omnara: launch response had no agent id: %s", truncate(raw, 200))
	}
	return parsed.agentID(), nil
}

// --- input --------------------------------------------------------------

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type sendInputBody struct {
	ContentBlocks []contentBlock `json:"content_blocks"`
	DeliveryMode  string         `json:"delivery_mode"`
}

// SendInput delivers one learner turn into an existing conversation. The
// reply is observed on the event stream, not in this response. Delivery is
// "queued": if the agent is mid-turn the input waits rather than interrupting.
func (c *Client) SendInput(ctx context.Context, agentID, text string) error {
	body, err := json.Marshal(sendInputBody{
		ContentBlocks: []contentBlock{{Type: "text", Text: text}},
		DeliveryMode:  "queued",
	})
	if err != nil {
		return fmt.Errorf("omnara: marshal input body: %w", err)
	}
	_, err = c.doWithRetry(ctx, http.MethodPost, c.agentsPath()+"/"+url.PathEscape(agentID)+"/inputs", body)
	return err
}

// --- events -----------------------------------------------------------

// StreamEvents opens the agent's SSE event timeline starting after
// afterSequence (0 = from the beginning). The caller owns the returned
// ReadCloser and must Close it; the stream ends when ctx is cancelled or
// Omnara hangs up. No retry — the SSE relay handles reconnection by reopening
// with a higher afterSequence.
func (c *Client) StreamEvents(ctx context.Context, agentID string, afterSequence int) (io.ReadCloser, error) {
	u := c.agentsPath() + "/" + url.PathEscape(agentID) + "/events/stream?stream_deltas=true"
	if afterSequence > 0 {
		u += "&after_sequence=" + strconv.Itoa(afterSequence)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "text/event-stream")

	resp, err := c.stream.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if resp.StatusCode/100 != 2 {
		payload, _ := io.ReadAll(io.LimitReader(resp.Body, unaryBodyLimit))
		resp.Body.Close()
		return nil, statusError(resp.StatusCode, payload)
	}
	return resp.Body, nil
}

// GetEvents reads the agent timeline non-streaming. It is the fallback/test
// seam for StreamEvents and is not on the hot path.
func (c *Client) GetEvents(ctx context.Context, agentID string, afterSequence int) ([]Event, error) {
	u := c.agentsPath() + "/" + url.PathEscape(agentID) + "/events?limit=100"
	if afterSequence > 0 {
		u += "&after_sequence=" + strconv.Itoa(afterSequence)
	}
	raw, err := c.doWithRetry(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Items []struct {
			Type     string          `json:"type"`
			Sequence int             `json:"sequence"`
			Data     json.RawMessage `json:"data"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("omnara: decode events: %w", err)
	}
	out := make([]Event, len(parsed.Items))
	for i, it := range parsed.Items {
		out[i] = Event{Type: it.Type, Sequence: it.Sequence, Data: it.Data}
	}
	return out, nil
}

// --- transport ------------------------------------------------------------

// doWithRetry issues a JSON request and retries a small number of times on
// 429 / 5xx / network error (linear backoff, context-aware). Other 4xx fail
// fast. A 404 maps to ErrAgentNotFound; an exhausted retryable failure maps to
// ErrUnavailable.
func (c *Client) doWithRetry(ctx context.Context, method, u string, body []byte) ([]byte, error) {
	var lastErr error
	for attempt := 1; attempt <= maxUnaryAttempts; attempt++ {
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, u, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("%w: %v", ErrUnavailable, err)
		} else {
			payload, readErr := readLimited(resp)
			if resp.StatusCode/100 == 2 {
				return payload, nil
			}
			lastErr = statusError(resp.StatusCode, payload)
			if readErr != nil {
				lastErr = fmt.Errorf("%w: %v", ErrUnavailable, readErr)
			}
			if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode/100 != 5 {
				return nil, lastErr // 4xx (incl. 404) — no point retrying
			}
		}
		if attempt < maxUnaryAttempts {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * 400 * time.Millisecond):
			}
		}
	}
	if errors.Is(lastErr, ErrUnavailable) || lastErr == nil {
		return nil, lastErr
	}
	// Retryable status that never recovered.
	return nil, fmt.Errorf("%w: %v", ErrUnavailable, lastErr)
}

func statusError(code int, payload []byte) error {
	if code == http.StatusNotFound {
		return ErrAgentNotFound
	}
	msg := strings.TrimSpace(string(payload))
	if code == http.StatusServiceUnavailable {
		return fmt.Errorf("%w: %s", ErrUnavailable, truncate([]byte(msg), 300))
	}
	return fmt.Errorf("omnara: HTTP %d: %s", code, truncate([]byte(msg), 300))
}

func readLimited(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, unaryBodyLimit))
}

func truncate(b []byte, n int) string {
	if len(b) <= n {
		return string(b)
	}
	return string(b[:n]) + "…"
}
