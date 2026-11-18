package vocab

import "testing"

func TestCEFRMarkers(t *testing.T) {
	for _, language := range []string{"es", "en"} {
		markers := CEFRMarkers(language)
		if len(markers) != 6 {
			t.Fatalf("%s: got %d markers, want 6", language, len(markers))
		}
		for i := 1; i < len(markers); i++ {
			if markers[i].WordCount <= markers[i-1].WordCount {
				t.Errorf("%s: %s (%d) must exceed %s (%d)", language, markers[i].Level, markers[i].WordCount, markers[i-1].Level, markers[i-1].WordCount)
			}
		}
	}
	if CEFRMarkers("fr") != nil {
		t.Error("unknown language should have no markers")
	}
}
