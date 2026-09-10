package omnara

import (
	"bufio"
	"encoding/json"
	"io"
	"strconv"
	"strings"
)

// Event is one frame off the SSE timeline. Sequence is 0 for the "unsaved"
// frame types (model_output_delta, tool_call_update, error) that Omnara does
// not replay on reconnect.
type Event struct {
	Type     string
	Sequence int
	Data     json.RawMessage
}

// Saved frame types (carry a sequence, replayed on reconnect).
const (
	EventAgentInput        = "agent_input"
	EventModelOutput       = "model_output"
	EventToolResult        = "tool_result"
	EventContextCheckpoint = "context_checkpoint"
)

// Unsaved frame types.
const (
	EventModelOutputDelta = "model_output_delta"
	EventToolCallUpdate   = "tool_call_update"
	EventError            = "error"
)

// EventScanner reads an Omnara SSE body one frame at a time. Heartbeat
// comment lines (":" prefix) are skipped. Usage mirrors bufio.Scanner:
//
//	sc := omnara.ScanEvents(body)
//	for sc.Scan() {
//	    ev := sc.Event()
//	}
//	if err := sc.Err(); err != nil { ... }
type EventScanner struct {
	r   *bufio.Reader
	cur Event
	err error
}

func ScanEvents(r io.Reader) *EventScanner {
	return &EventScanner{r: bufio.NewReaderSize(r, 64*1024)}
}

func (s *EventScanner) Scan() bool {
	if s.err != nil {
		return false
	}
	var (
		eventType string
		dataParts []string
		id        int
		haveAny   bool
	)
	for {
		line, err := s.r.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimRight(line, "\r\n")
			switch {
			case trimmed == "":
				if haveAny {
					s.cur = Event{
						Type:     eventType,
						Sequence: id,
						Data:     json.RawMessage(strings.Join(dataParts, "\n")),
					}
					return true
				}
				// blank line with nothing buffered — keep reading
			case strings.HasPrefix(trimmed, ":"):
				// heartbeat / comment
			case strings.HasPrefix(trimmed, "event:"):
				eventType = strings.TrimSpace(trimmed[len("event:"):])
				haveAny = true
			case strings.HasPrefix(trimmed, "data:"):
				dataParts = append(dataParts, strings.TrimPrefix(strings.TrimSpace(trimmed[len("data:"):]), " "))
				haveAny = true
			case strings.HasPrefix(trimmed, "id:"):
				if n, e := strconv.Atoi(strings.TrimSpace(trimmed[len("id:"):])); e == nil {
					id = n
				}
				haveAny = true
			}
		}
		if err != nil {
			if err == io.EOF && haveAny {
				s.cur = Event{Type: eventType, Sequence: id, Data: json.RawMessage(strings.Join(dataParts, "\n"))}
				s.err = io.EOF
				return true
			}
			s.err = err
			return false
		}
	}
}

func (s *EventScanner) Event() Event { return s.cur }

// Err returns the first non-EOF read error, or nil at a clean end of stream.
func (s *EventScanner) Err() error {
	if s.err == io.EOF {
		return nil
	}
	return s.err
}

type contentBlockJSON struct {
	Type      string `json:"type"`
	BlockType string `json:"block_type"`
	Text      string `json:"text"`
	Delta     string `json:"delta"`
}

// isVisible reports whether a content block is learner-facing prose. Omnara
// emits "reasoning" (and, on tool turns, "tool_use"/"tool_result") blocks
// alongside the "text" answer; only "text" is shown.
func (c contentBlockJSON) isVisible() bool {
	t := c.Type
	if t == "" {
		t = c.BlockType
	}
	return t == "" || t == "text"
}

func (c contentBlockJSON) content() string {
	if c.Text != "" {
		return c.Text
	}
	return c.Delta
}

// TextDelta pulls the incremental text chunk out of a model_output_delta
// frame. The live delta shape is not pinned by the public docs (deltas do not
// replay, so they cannot be captured from a finished agent); a few shapes are
// tolerated, and reasoning deltas are dropped.
func TextDelta(e Event) (string, bool) {
	if len(e.Data) == 0 {
		return "", false
	}
	// Flat: {"text": "...", "type": "text"} or {"delta": "..."}
	var flat contentBlockJSON
	if err := json.Unmarshal(e.Data, &flat); err == nil {
		if s := flat.content(); s != "" && flat.isVisible() {
			return s, true
		}
	}
	// Nested: {"delta": {"text": "..."}}
	var nested struct {
		Delta contentBlockJSON `json:"delta"`
	}
	if err := json.Unmarshal(e.Data, &nested); err == nil {
		if s := nested.Delta.content(); s != "" && nested.Delta.isVisible() {
			return s, true
		}
	}
	// content_blocks form, same as model_output.
	if s, ok := textFromBlocks(e.Data); ok {
		return s, true
	}
	return "", false
}

// FinalText pulls the completed assistant message out of a model_output frame.
// Omnara's real shape is {"content_blocks":[{"text":"...","type":"text"},
// {"text":"...","type":"reasoning"}], ...}; only the "text" blocks are shown.
func FinalText(e Event) (string, bool) {
	if len(e.Data) == 0 {
		return "", false
	}
	if s, ok := textFromBlocks(e.Data); ok {
		return s, true
	}
	// Legacy / alternate shapes.
	var m struct {
		Text    string             `json:"text"`
		Content []contentBlockJSON `json:"content"`
	}
	if err := json.Unmarshal(e.Data, &m); err != nil {
		return "", false
	}
	if m.Text != "" {
		return m.Text, true
	}
	var b strings.Builder
	for _, c := range m.Content {
		if c.isVisible() {
			b.WriteString(c.content())
		}
	}
	if b.Len() > 0 {
		return b.String(), true
	}
	return "", false
}

func textFromBlocks(data json.RawMessage) (string, bool) {
	var m struct {
		ContentBlocks []contentBlockJSON `json:"content_blocks"`
	}
	if err := json.Unmarshal(data, &m); err != nil || len(m.ContentBlocks) == 0 {
		return "", false
	}
	var b strings.Builder
	for _, c := range m.ContentBlocks {
		if c.isVisible() {
			b.WriteString(c.content())
		}
	}
	if b.Len() == 0 {
		return "", false
	}
	return b.String(), true
}

// StopReason returns a model_output frame's stop_reason ("end_turn",
// "tool_use", …). Empty when absent.
func StopReason(e Event) string {
	if len(e.Data) == 0 {
		return ""
	}
	var m struct {
		StopReason string `json:"stop_reason"`
	}
	_ = json.Unmarshal(e.Data, &m)
	return m.StopReason
}

// ErrorMessage pulls a human-readable message out of an error frame.
func ErrorMessage(e Event) string {
	if len(e.Data) == 0 {
		return "the tutor service reported an error"
	}
	var m struct {
		Message string `json:"message"`
		Error   string `json:"error"`
		Detail  string `json:"detail"`
	}
	if err := json.Unmarshal(e.Data, &m); err == nil {
		switch {
		case m.Message != "":
			return m.Message
		case m.Error != "":
			return m.Error
		case m.Detail != "":
			return m.Detail
		}
	}
	return "the tutor service reported an error"
}
