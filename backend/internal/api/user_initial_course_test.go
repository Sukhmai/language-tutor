package api

import (
	"testing"

	coursev1 "github.com/sukhmai/language-tutor/internal/gen/course/v1"
)

func TestInitialCourse(t *testing.T) {
	enEs := &coursev1.Course{Language: "en", TargetLanguage: "es"}
	esEn := &coursev1.Course{Language: "es", TargetLanguage: "en"}

	tests := []struct {
		name       string
		preferred  *coursev1.Course
		wantLang   string
		wantTarget string
		wantSource string
	}{
		{"no guess", nil, "en", "es", "default"},
		{"empty guess", &coursev1.Course{}, "en", "es", "default"},
		{"Spanish guess", esEn, "es", "en", "inferred"},
		{"English guess", enEs, "en", "es", "inferred"},
		{"English speaker picks German", &coursev1.Course{Language: "en", TargetLanguage: "de"}, "en", "de", "inferred"},
		{"unknown pair falls back", &coursev1.Course{Language: "pt", TargetLanguage: "en"}, "en", "es", "inferred_unsupported"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lang, target, source := initialCourse(tt.preferred)
			if lang != tt.wantLang || target != tt.wantTarget || source != tt.wantSource {
				t.Fatalf("initialCourse() = (%q, %q, %q), want (%q, %q, %q)",
					lang, target, source, tt.wantLang, tt.wantTarget, tt.wantSource)
			}
		})
	}
}
