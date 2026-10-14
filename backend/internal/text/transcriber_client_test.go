package text

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestAssemblyAITranscriberUsesProvidedAudioURL(t *testing.T) {
	t.Parallel()

	const audioURL = "https://r2.example.test/audio.m4a?signature=short-lived"
	requests := 0
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		response := `{"id":"transcript-1"}`
		if req.Method == http.MethodPost {
			if req.URL.Path != "/v2/transcript" {
				t.Fatalf("POST path = %q, want /v2/transcript", req.URL.Path)
			}
			var body struct {
				AudioURL      string   `json:"audio_url"`
				LanguageCode  string   `json:"language_code"`
				SpeakerLabels bool     `json:"speaker_labels"`
				SpeechModels  []string `json:"speech_models"`
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			if body.AudioURL != audioURL {
				t.Errorf("audio_url = %q, want %q", body.AudioURL, audioURL)
			}
			if body.LanguageCode != "es" || !body.SpeakerLabels {
				t.Errorf("unexpected transcription options: %+v", body)
			}
		} else {
			if req.Method != http.MethodGet || req.URL.Path != "/v2/transcript/transcript-1" {
				t.Fatalf("poll request = %s %s", req.Method, req.URL.Path)
			}
			response = `{"status":"completed","utterances":[{"speaker":"A","start":0,"end":400,"confidence":0.99,"text":"Hola"}],"words":[{"text":"Hola","start":0,"end":400,"confidence":0.99,"speaker":"A"}]}`
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(response)),
			Request:    req,
		}, nil
	})}

	transcriber := &assemblyAITranscriber{apiKey: "test-key", client: client}
	transcript, err := transcriber.Transcribe(context.Background(), audioURL, TranscribeOptions{Language: "es"})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want one submit and one poll", requests)
	}
	if len(transcript.Turns) != 1 || transcript.Turns[0].Text != "Hola" {
		t.Fatalf("unexpected transcript: %+v", transcript)
	}
	if transcript.Language != "" {
		t.Fatalf("forced-language transcript reported detected language %q", transcript.Language)
	}
}

func TestAssemblyAITranscriberDetectsLanguage(t *testing.T) {
	t.Parallel()

	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		response := `{"id":"transcript-1"}`
		if req.Method == http.MethodPost {
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			if _, forced := body["language_code"]; forced {
				t.Errorf("detection request must not force language_code: %+v", body)
			}
			if _, gated := body["language_confidence_threshold"]; gated {
				t.Errorf("detection request must not set a confidence threshold: %+v", body)
			}
			if body["language_detection"] != true {
				t.Errorf("language_detection = %v, want true", body["language_detection"])
			}
			options, _ := body["language_detection_options"].(map[string]any)
			expected, _ := options["expected_languages"].([]any)
			if len(expected) != 2 || expected[0] != "es" || expected[1] != "en" || options["fallback_language"] != "auto" || options["code_switching"] != true {
				t.Errorf("unexpected detection options: %+v", options)
			}
		} else {
			response = `{"status":"completed","language_code":"en","language_confidence":0.97,"language_detection_results":{"code_switching_languages":[{"language_code":"en","confidence":0.81},{"language_code":"es","confidence":0.19}]},"utterances":[{"speaker":"A","start":0,"end":400,"confidence":0.99,"text":"Hello"}],"words":[{"text":"Hello","start":0,"end":400,"confidence":0.99,"speaker":"A"}]}`
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(response)),
			Request:    req,
		}, nil
	})}

	transcriber := &assemblyAITranscriber{apiKey: "test-key", client: client}
	transcript, err := transcriber.Transcribe(context.Background(), "https://r2.example.test/a.m4a", TranscribeOptions{
		Language: "es", DetectAmong: []string{"es", "en"},
	})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if transcript.Language != "en" || transcript.LanguageConfidence != 0.97 {
		t.Fatalf("detected = %q (%.2f), want en (0.97)", transcript.Language, transcript.LanguageConfidence)
	}
	if len(transcript.LanguageCandidates) != 2 || transcript.LanguageCandidates[1].Code != "es" || transcript.LanguageCandidates[1].Confidence != 0.19 {
		t.Fatalf("unexpected language candidates: %+v", transcript.LanguageCandidates)
	}
}
