package api

import (
	"strings"
	"testing"
)

func TestValidateFeedback(t *testing.T) {
	tests := []struct {
		name                                string
		category, message, route, lang, src string
		wantErr                             bool
	}{
		{name: "valid", category: "idea", message: "Add listening drills", route: "/practice", lang: "es", src: "mobile_sheet"},
		{name: "empty message", category: "bug", route: "/", lang: "es", src: "desktop_menu", wantErr: true},
		{name: "unknown category", category: "praise", message: "Nice", route: "/", lang: "es", src: "desktop_menu", wantErr: true},
		{name: "absolute URL", category: "bug", message: "Broken", route: "https://example.com/private", lang: "es", src: "desktop_menu", wantErr: true},
		{name: "unknown source", category: "bug", message: "Broken", route: "/", lang: "es", src: "email", wantErr: true},
		{name: "too long", category: "other", message: strings.Repeat("ñ", maxFeedbackMessageRunes+1), route: "/", lang: "es", src: "desktop_menu", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateFeedback(tt.category, tt.message, tt.route, tt.lang, tt.src)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateFeedback() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
