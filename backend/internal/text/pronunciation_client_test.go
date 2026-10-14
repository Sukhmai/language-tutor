package text

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

const azureDetailedBody = `{
  "RecognitionStatus": "Success",
  "DisplayText": "hola mundo",
  "NBest": [{
    "Confidence": 0.97,
    "PronunciationAssessment": {
      "AccuracyScore": 91.0, "FluencyScore": 84.0, "CompletenessScore": 100.0, "PronScore": 88.5
    },
    "Words": [
      {
        "Word": "hola", "Offset": 3000000, "Duration": 4000000,
        "PronunciationAssessment": { "AccuracyScore": 95.0, "ErrorType": "None" },
        "Phonemes": [
          { "Phoneme": "o", "PronunciationAssessment": { "AccuracyScore": 96.0 } },
          { "Phoneme": "l", "PronunciationAssessment": { "AccuracyScore": 90.0 } }
        ]
      },
      {
        "Word": "mundo", "Offset": 8000000, "Duration": 5000000,
        "PronunciationAssessment": { "AccuracyScore": 40.0, "ErrorType": "Mispronunciation" },
        "Phonemes": []
      }
    ]
  }]
}`

func newTestScorer(t *testing.T, handler http.HandlerFunc) (*azurePronunciationScorer, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &azurePronunciationScorer{key: "k", host: srv.URL, client: srv.Client()}, srv
}

func TestAzureScoreMapsDetailedResponse(t *testing.T) {
	scorer, _ := newTestScorer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Ocp-Apim-Subscription-Key"); got != "k" {
			t.Errorf("subscription key header = %q", got)
		}
		if r.Header.Get("Pronunciation-Assessment") == "" {
			t.Error("missing Pronunciation-Assessment header")
		}
		w.Write([]byte(azureDetailedBody))
	})

	got, err := scorer.Score(context.Background(), ScoreRequest{Language: "es", ReferenceText: "hola mundo", WAV: []byte("wav")})
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	if got.Accuracy != 91 || got.Fluency != 84 || got.Completeness != 100 || got.PronScore != 88.5 {
		t.Fatalf("overall scores = %+v", got)
	}
	if len(got.Words) != 2 {
		t.Fatalf("got %d words, want 2", len(got.Words))
	}
	if got.Words[0].Surface != "hola" || got.Words[0].Score != 95 || got.Words[0].ErrorType != "none" {
		t.Errorf("word[0] = %+v", got.Words[0])
	}
	if got.Words[0].StartMillis != 300 || got.Words[0].DurationMillis != 400 {
		t.Errorf("word[0] timing = %d,%d ms (want 300,400)", got.Words[0].StartMillis, got.Words[0].DurationMillis)
	}
	if len(got.Words[0].Phonemes) != 2 || got.Words[0].Phonemes[0].Symbol != "o" || got.Words[0].Phonemes[0].Score != 96 {
		t.Errorf("word[0] phonemes = %+v", got.Words[0].Phonemes)
	}
	if got.Words[1].ErrorType != "mispronunciation" {
		t.Errorf("word[1] error type = %q", got.Words[1].ErrorType)
	}
	if len(got.Raw) == 0 {
		t.Error("Raw payload not retained")
	}
}

func TestAzureScoreNoMatchIsTypedError(t *testing.T) {
	scorer, _ := newTestScorer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"RecognitionStatus":"NoMatch","NBest":[]}`))
	})
	_, err := scorer.Score(context.Background(), ScoreRequest{Language: "es", ReferenceText: "hola", WAV: []byte("x")})
	if !errors.Is(err, ErrNoSpeechRecognized) {
		t.Fatalf("err = %v, want ErrNoSpeechRecognized", err)
	}
}

func TestAzureScoreRetriesOn503(t *testing.T) {
	var calls int
	scorer, _ := newTestScorer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(azureDetailedBody))
	})
	if _, err := scorer.Score(context.Background(), ScoreRequest{Language: "es", ReferenceText: "hola mundo", WAV: []byte("x")}); err != nil {
		t.Fatalf("Score after retries: %v", err)
	}
	if calls != 3 {
		t.Fatalf("made %d calls, want 3", calls)
	}
}

func TestAzureScore4xxFailsFast(t *testing.T) {
	var calls int
	scorer, _ := newTestScorer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusUnauthorized)
	})
	if _, err := scorer.Score(context.Background(), ScoreRequest{Language: "es", ReferenceText: "hola", WAV: []byte("x")}); err == nil {
		t.Fatal("expected error on 401")
	}
	if calls != 1 {
		t.Fatalf("made %d calls, want 1 (no retry on 4xx)", calls)
	}
}

func TestAzureLocaleMapping(t *testing.T) {
	for in, want := range map[string]string{"es": "es-ES", "ES": "es-ES", "en": "en-US", "EN": "en-US", "fr": "fr-FR", "de": "de-DE", "it": "it-IT", "es-MX": "es-MX"} {
		if got := azureLocale(in); got != want {
			t.Errorf("azureLocale(%q) = %q, want %q", in, got, want)
		}
	}
}
