package analytics

import (
	"log/slog"
	"strings"

	"github.com/google/uuid"
	posthog "github.com/posthog/posthog-go"
)

const defaultHost = "https://us.i.posthog.com"

// Client is the single analytics boundary for backend services. It is disabled
// when POSTHOG_PROJECT_TOKEN is unset, keeping tests and local development free
// of network calls.
type Client struct {
	client posthog.Client
}

func NewFromEnv(getenv func(string) string, service string) *Client {
	token := strings.TrimSpace(getenv("POSTHOG_PROJECT_TOKEN"))
	if token == "" {
		return &Client{}
	}
	host := strings.TrimSpace(getenv("POSTHOG_HOST"))
	if host == "" {
		host = defaultHost
	}
	client, err := posthog.NewWithConfig(token, posthog.Config{
		Endpoint: host,
		DefaultEventProperties: posthog.Properties{
			"service": service,
		},
	})
	if err != nil {
		slog.Error("analytics: initialize PostHog", "service", service, "err", err)
		return &Client{}
	}
	return &Client{client: client}
}

// Capture is deliberately best-effort: analytics must never change product
// behavior. Properties must contain metadata only, never learner-authored text,
// transcript content, OAuth profiles, URLs, or audio.
func (c *Client) Capture(distinctID, event string, properties map[string]any) {
	c.capture(distinctID, event, "", properties)
}

// CaptureOnce assigns a stable UUID so PostHog can deduplicate events emitted
// by retried or manually replayed background jobs. eventKey must uniquely name
// the completed operation, such as a text or attempt UUID.
func (c *Client) CaptureOnce(distinctID, event, eventKey string, properties map[string]any) {
	if eventKey == "" {
		c.Capture(distinctID, event, properties)
		return
	}
	eventUUID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(event+":"+eventKey)).String()
	c.capture(distinctID, event, eventUUID, properties)
}

func (c *Client) capture(distinctID, event, eventUUID string, properties map[string]any) {
	if c == nil || c.client == nil || distinctID == "" || event == "" {
		return
	}
	if properties == nil {
		properties = map[string]any{}
	}
	if err := c.client.Enqueue(posthog.Capture{
		Uuid:       eventUUID,
		DistinctId: distinctID,
		Event:      event,
		Properties: posthog.Properties(properties),
	}); err != nil {
		slog.Warn("analytics: queue event", "event", event, "err", err)
	}
}

func (c *Client) Close() {
	if c == nil || c.client == nil {
		return
	}
	if err := c.client.Close(); err != nil {
		slog.Warn("analytics: close PostHog client", "err", err)
	}
}
