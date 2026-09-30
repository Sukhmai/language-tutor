package api

import (
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestVideoSection(t *testing.T) {
	tests := []struct{ kind, prompt, want string }{
		{"cloze", "focus", "focus"},
		{"recognition", "warmup", "warmup"},
		{"shadow", "transfer", "transfer"},
		// Four-item sets carry no section in the prompt.
		{"shadow", "", "warmup"},
		{"dictation", "", "warmup"},
		{"use", "", "production"},
		{"meaning", "", "focus"},
		{"comprehension", "", "focus"},
	}
	for _, test := range tests {
		if got := videoSection(test.kind, test.prompt); got != test.want {
			t.Errorf("videoSection(%q, %q) = %q, want %q", test.kind, test.prompt, got, test.want)
		}
	}
}

func TestFoldWordMoves(t *testing.T) {
	events := []videoWordEvent{
		{word: "a", before: 0.5, hasBefore: true, after: 0.62}, // learning → familiar
		{word: "b", after: 0.3},                                // first evidence ever: new → learning
		{word: "a", before: 0.62, hasBefore: true, after: 0.8}, // still a: → strong
		{word: "c", before: 0.8, hasBefore: true, after: 0.7},  // strong → familiar
		{word: "d", before: 0.65, hasBefore: true, after: 0.7}, // familiar held
	}
	got := foldWordMoves(events)
	want := []videoWordMove{
		{word: "a", from: "learning", to: "strong"},
		{word: "b", from: "new", to: "learning"},
		{word: "c", from: "strong", to: "familiar"},
		{word: "d", from: "familiar", to: "familiar"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("foldWordMoves = %+v, want %+v", got, want)
	}
	up, down := countMoves(got)
	if up != 2 || down != 1 {
		t.Fatalf("countMoves = %d up %d down, want 2 up 1 down", up, down)
	}
}

func TestArcOutcome(t *testing.T) {
	if got := arcOutcome(pgtype.Bool{}); got != "" {
		t.Errorf("pending = %q", got)
	}
	if got := arcOutcome(pgtype.Bool{Bool: true, Valid: true}); got != "correct" {
		t.Errorf("correct = %q", got)
	}
	if got := arcOutcome(pgtype.Bool{Valid: true}); got != "wrong" {
		t.Errorf("wrong = %q", got)
	}
}

func TestProductionPoints(t *testing.T) {
	if got := productionPoints([]byte(`{"points":4,"target_use":"correct"}`)); got != 4 {
		t.Errorf("points = %d, want 4", got)
	}
	if got := productionPoints([]byte(`{"points":0}`)); got != 0 {
		t.Errorf("zero points = %d, want 0", got)
	}
	if got := productionPoints(nil); got != -1 {
		t.Errorf("missing = %d, want -1", got)
	}
}
