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
		flag       string
		preferred  *coursev1.Course
		wantLang   string
		wantTarget string
		wantSource string
	}{
		{"no guess", "", nil, "es", "en", "default"},
		{"empty guess", "true", &coursev1.Course{}, "es", "en", "default"},
		{"supported guess", "", esEn, "es", "en", "inferred"},
		{"en->es with flag on", "true", enEs, "en", "es", "inferred"},
		{"en->es with flag off falls back", "", enEs, "es", "en", "inferred_unsupported"},
		{"unknown pair falls back", "true", &coursev1.Course{Language: "fr", TargetLanguage: "en"}, "es", "en", "inferred_unsupported"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("EN_ES_ENABLED", tt.flag)
			lang, target, source := initialCourse(tt.preferred)
			if lang != tt.wantLang || target != tt.wantTarget || source != tt.wantSource {
				t.Fatalf("initialCourse() = (%q, %q, %q), want (%q, %q, %q)",
					lang, target, source, tt.wantLang, tt.wantTarget, tt.wantSource)
			}
		})
	}
}
