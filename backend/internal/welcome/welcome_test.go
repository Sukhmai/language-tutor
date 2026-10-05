package welcome

import (
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	const valid = `{"text":{"content":"Sí.","language":"es","target_language":"en","analyzed_at":"now","translated_at":"now"},"tokens":[{"position":0,"surface":"Sí","lemma":"sí","pos":"ADV","translation":"Yes","lexeme_id":"lexeme","start_offset":0,"end_offset":2},{"position":1,"surface":".","lemma":".","pos":"PUNCT","start_offset":2,"end_offset":3}],"sentences":[{"position":0,"source_start_offset":0,"source_end_offset":3,"token_start":0,"token_end":1,"source_text":"Sí.","translation":"Yes."}],"track":null,"timings":[]}`
	video := strings.Replace(valid, `"content":"Sí."`, `"url":"https://www.youtube.com/watch?v=ntTsSyefIvc","content":"Sí."`, 1)
	video = strings.Replace(video, `"track":null`, `"track":{"audio_asset_id":"asset","waveform_peaks":"\\x4c80","waveform_peak_hz":10}`, 1)
	timed := strings.Replace(video, `"timings":[]`, `"timings":[{"position":0,"start_millis":100,"end_millis":500}]`, 1)
	completeVideo := strings.Replace(timed, `"timings":[`, `"excerpts":[{"token_start":0,"token_end":1}],"timings":[`, 1)
	for _, tc := range []struct {
		name, payload string
		bad           bool
	}{
		{"transcript without video", valid, false},
		{"video with real timings", completeVideo, false},
		{"video missing waveform", strings.Replace(completeVideo, `"waveform_peaks":"\\x4c80"`, `"waveform_peaks":null`, 1), true},
		{"video missing word timing", video, true},
		{"video missing excerpt plan", timed, true},
		{"video excerpt out of range", strings.Replace(completeVideo, `"token_end":1}]`, `"token_end":2}]`, 1), true},
		{"video invalid timing", strings.Replace(completeVideo, `"end_millis":500`, `"end_millis":50`, 1), true},
		{"invalid JSON", "{", true},
		{"missing analysis", strings.Replace(valid, `"analyzed_at":"now"`, `"analyzed_at":null`, 1), true},
		{"missing word translation", strings.Replace(valid, `"translation":"Yes"`, `"translation":"…"`, 1), true},
		{"bad rune offset", strings.Replace(valid, `"end_offset":2`, `"end_offset":3`, 1), true},
		{"missing sentence coverage", strings.Replace(valid, `"token_start":0`, `"token_start":1`, 1), true},
		{"video requires audio", strings.Replace(valid, `"content":"Sí."`, `"url":"https://www.youtube.com/watch?v=dQw4w9WgXcQ","content":"Sí."`, 1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := Validate([]byte(tc.payload)); (err != nil) != tc.bad {
				t.Fatalf("Validate() = %v, want error %v", err, tc.bad)
			}
		})
	}
}
