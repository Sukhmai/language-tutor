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
	transcript, err := transcriber.Transcribe(context.Background(), audioURL, "es")
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want one submit and one poll", requests)
	}
	if len(transcript.Turns) != 1 || transcript.Turns[0].Text != "Hola" {
		t.Fatalf("unexpected transcript: %+v", transcript)
	}
}
