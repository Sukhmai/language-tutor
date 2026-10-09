package api

import "testing"

func TestTranslationChunksToProto(t *testing.T) {
	got := translationChunksToProto([]byte(`[{"token_start":2,"token_end":4,"target_start":9,"target_end":20}]`))
	if len(got) != 1 || got[0].TokenStart != 2 || got[0].TokenEnd != 4 || got[0].TargetStart != 9 || got[0].TargetEnd != 20 {
		t.Fatalf("got %v", got)
	}
	for _, raw := range []string{"", "[]", "null", "not json"} {
		if got := translationChunksToProto([]byte(raw)); len(got) != 0 {
			t.Errorf("%q: got %v, want none", raw, got)
		}
	}
}
