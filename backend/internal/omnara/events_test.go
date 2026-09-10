package omnara

import (
	"strings"
	"testing"
)

// Shapes taken from a real Omnara stream: `:` comments, id/event/data frames,
// content_blocks on model_output with a "reasoning" block alongside "text".
const sampleStream = `: ok

id: 1
event: agent_input
data: {"content_blocks":[],"input_kind":"config_change","sequence":1}

: heartbeat

event: model_output_delta
data: {"text":"Es ","type":"text"}

event: model_output_delta
data: {"delta":"el "}

event: model_output_delta
data: {"text":"...","type":"reasoning"}

event: model_output_delta
data: {"delta":{"text":"presente."}}

id: 3
event: model_output
data: {"content_blocks":[{"text":"thinking...","type":"reasoning"},{"text":"Es el presente.","type":"text"}],"stop_reason":"end_turn","sequence":3}

`

func TestScanEventsParsesFramesAndSkipsHeartbeats(t *testing.T) {
	sc := ScanEvents(strings.NewReader(sampleStream))

	var types []string
	var deltas []string
	var final string
	for sc.Scan() {
		ev := sc.Event()
		types = append(types, ev.Type)
		switch ev.Type {
		case EventModelOutputDelta:
			if d, ok := TextDelta(ev); ok {
				deltas = append(deltas, d)
			}
		case EventModelOutput:
			if f, ok := FinalText(ev); ok {
				final = f
			}
			if ev.Sequence != 3 {
				t.Errorf("model_output sequence = %d, want 3", ev.Sequence)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan err: %v", err)
	}

	wantTypes := []string{
		EventAgentInput,
		EventModelOutputDelta, EventModelOutputDelta, EventModelOutputDelta, EventModelOutputDelta,
		EventModelOutput,
	}
	if strings.Join(types, ",") != strings.Join(wantTypes, ",") {
		t.Fatalf("frame types = %v, want %v", types, wantTypes)
	}
	// The "reasoning" delta is dropped; visible deltas concatenate.
	if got := strings.Join(deltas, ""); got != "Es el presente." {
		t.Fatalf("accumulated deltas = %q, want %q", got, "Es el presente.")
	}
	// model_output: the reasoning block is excluded, only the text block shows.
	if final != "Es el presente." {
		t.Fatalf("final text = %q, want %q", final, "Es el presente.")
	}
}

func TestStopReason(t *testing.T) {
	end := Event{Type: EventModelOutput, Data: []byte(`{"stop_reason":"end_turn"}`)}
	if StopReason(end) != "end_turn" {
		t.Fatalf("StopReason = %q, want end_turn", StopReason(end))
	}
	tool := Event{Type: EventModelOutput, Data: []byte(`{"stop_reason":"tool_use"}`)}
	if StopReason(tool) != "tool_use" {
		t.Fatalf("StopReason = %q, want tool_use", StopReason(tool))
	}
}

func TestErrorMessageExtraction(t *testing.T) {
	ev := Event{Type: EventError, Data: []byte(`{"message":"model provider timeout"}`)}
	if got := ErrorMessage(ev); got != "model provider timeout" {
		t.Fatalf("ErrorMessage = %q", got)
	}
	if got := ErrorMessage(Event{Type: EventError}); got == "" {
		t.Fatal("ErrorMessage should have a fallback for empty data")
	}
}
