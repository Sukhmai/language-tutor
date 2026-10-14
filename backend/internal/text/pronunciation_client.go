package text

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// PronunciationScorer produces segmental pronunciation scores (accuracy,
// fluency, completeness, and per-word / per-phoneme detail) for one recorded
// utterance read against a known reference text. It is provider-neutral so a
// second vendor can be benchmarked without touching the handler.
type PronunciationScorer interface {
	Score(ctx context.Context, req ScoreRequest) (*ScoreResult, error)
}

// ScoreRequest is one scored attempt. WAV is a single utterance, 16 kHz mono
// PCM WAV; Language is the text's BCP-47-ish code (e.g. "es"), which the
// implementation maps to a provider locale.
type ScoreRequest struct {
	Language      string
	ReferenceText string
	WAV           []byte
}

// ScoreResult normalizes every provider onto a 0..100 scale and a common
// word-error vocabulary. Raw is the provider's verbatim payload, persisted so a
// composite score can be recomputed or a provider swapped later.
type ScoreResult struct {
	PronScore    float64
	Accuracy     float64
	Fluency      float64
	Completeness float64
	Words        []ScoredWord
	Raw          json.RawMessage
}

// ScoredWord carries one reference word as the scorer heard it. ErrorType is
// one of: "none", "mispronunciation", "omission", "insertion". Start/Duration
// are milliseconds into the recording, used by the prosody job to line the
// learner's words up against the native track.
type ScoredWord struct {
	Surface        string
	Score          float64
	ErrorType      string
	StartMillis    int
	DurationMillis int
	Phonemes       []ScoredPhoneme
}

// ScoredPhoneme is one phoneme's 0..100 accuracy. Symbol is the provider's own
// label; there is no IPA for Spanish.
type ScoredPhoneme struct {
	Symbol string
	Score  float64
}

// ErrNoSpeechRecognized is returned when the scorer received the audio but
// found no scoreable speech in it (silence, noise, wrong language). The handler
// turns this into a "couldn't score that take, try again" rather than a 500.
var ErrNoSpeechRecognized = errors.New("pronunciation: no speech recognized in the recording")

// azurePronunciationScorer talks to Azure AI Speech's "short audio" REST
// endpoint with a Pronunciation-Assessment header. This is the only Azure path
// reachable from Go (there is no Go Speech SDK) and it fully covers the
// scripted/read scenario shadowing needs.
type azurePronunciationScorer struct {
	key    string
	host   string // scheme + host, e.g. https://eastus.stt.speech.microsoft.com
	client *http.Client
}

func NewAzurePronunciationScorer(key, region string) PronunciationScorer {
	// The request carries a whole (small) WAV body and the caller's context
	// owns the deadline; a fixed client timeout would reject a valid upload on
	// a slow connection. A generous ceiling still guards against a hung socket.
	return &azurePronunciationScorer{
		key:    key,
		host:   fmt.Sprintf("https://%s.stt.speech.microsoft.com", region),
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

// azureLocales maps our language codes to the pronunciation-assessment locales
// Azure supports. Use the standard national locale for each course language.
var azureLocales = map[string]string{
	"es": "es-ES",
	"en": "en-US",
	"fr": "fr-FR",
	"de": "de-DE",
	"it": "it-IT",
}

func azureLocale(language string) string {
	if strings.Contains(language, "-") {
		return language
	}
	if locale, ok := azureLocales[strings.ToLower(language)]; ok {
		return locale
	}
	return language
}

func (c *azurePronunciationScorer) Score(ctx context.Context, req ScoreRequest) (*ScoreResult, error) {
	params := map[string]string{
		"ReferenceText":           req.ReferenceText,
		"GradingSystem":           "HundredMark",
		"Granularity":             "Phoneme",
		"Dimension":               "Comprehensive",
		"EnableMiscue":            "True",
		"EnableProsodyAssessment": "False", // Prosody is scored locally from the pitch contour.
	}
	paJSON, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("pronunciation: marshal assessment params: %w", err)
	}

	url := fmt.Sprintf(
		"%s/speech/recognition/conversation/cognitiveservices/v1?language=%s&format=detailed",
		c.host, azureLocale(req.Language),
	)

	body, err := c.postWithRetry(ctx, url, string(paJSON), req.WAV)
	if err != nil {
		return nil, err
	}

	var parsed azureDetailedResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("pronunciation: decode Azure response: %w", err)
	}
	if !strings.EqualFold(parsed.RecognitionStatus, "Success") || len(parsed.NBest) == 0 {
		// NoMatch, InitialSilenceTimeout, BabbleTimeout, etc. -- the audio
		// arrived but held nothing scoreable.
		return nil, fmt.Errorf("%w (status %q)", ErrNoSpeechRecognized, parsed.RecognitionStatus)
	}

	best := parsed.NBest[0]
	pa := best.assessment()
	result := &ScoreResult{
		PronScore:    pa.PronScore,
		Accuracy:     pa.AccuracyScore,
		Fluency:      pa.FluencyScore,
		Completeness: pa.CompletenessScore,
		Raw:          json.RawMessage(body),
	}
	for _, w := range best.Words {
		wpa := w.assessment()
		word := ScoredWord{
			Surface:        w.Word,
			Score:          wpa.AccuracyScore,
			ErrorType:      normalizeErrorType(wpa.ErrorType),
			StartMillis:    hundredNanosToMillis(w.Offset),
			DurationMillis: hundredNanosToMillis(w.Duration),
		}
		for _, p := range w.Phonemes {
			word.Phonemes = append(word.Phonemes, ScoredPhoneme{
				Symbol: p.Phoneme,
				Score:  p.assessment().AccuracyScore,
			})
		}
		result.Words = append(result.Words, word)
	}
	return result, nil
}

// postWithRetry sends the audio once and retries a small number of times on
// 429 / 5xx, which Azure returns for transient throttling. 4xx other than 429
// is a caller error (bad key, malformed body) and fails fast.
func (c *azurePronunciationScorer) postWithRetry(ctx context.Context, url, paHeader string, wav []byte) ([]byte, error) {
	const maxAttempts = 3
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(wav))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Ocp-Apim-Subscription-Key", c.key)
		req.Header.Set("Content-Type", "audio/wav; codecs=audio/pcm; samplerate=16000")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Pronunciation-Assessment", base64.StdEncoding.EncodeToString([]byte(paHeader)))

		resp, err := c.client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("pronunciation: call Azure: %w", err)
		} else {
			payload, readErr := readLimited(resp)
			if resp.StatusCode/100 == 2 {
				return payload, nil
			}
			lastErr = fmt.Errorf("pronunciation: Azure HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(payload)))
			if readErr != nil {
				lastErr = readErr
			}
			if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode/100 != 5 {
				return nil, lastErr
			}
		}
		if attempt < maxAttempts {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * 400 * time.Millisecond):
			}
		}
	}
	return nil, lastErr
}

func readLimited(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

// --- Azure detailed response. Score fields are tolerated at either the flat
// or the nested ("PronunciationAssessment") position the REST API has used
// across versions. ---

type azurePA struct {
	AccuracyScore     float64 `json:"AccuracyScore"`
	FluencyScore      float64 `json:"FluencyScore"`
	CompletenessScore float64 `json:"CompletenessScore"`
	PronScore         float64 `json:"PronScore"`
	ErrorType         string  `json:"ErrorType"`
}

type azureDetailedResponse struct {
	RecognitionStatus string       `json:"RecognitionStatus"`
	NBest             []azureNBest `json:"NBest"`
}

type azureNBest struct {
	azurePA
	PronunciationAssessment *azurePA    `json:"PronunciationAssessment"`
	Words                   []azureWord `json:"Words"`
}

func (n azureNBest) assessment() azurePA {
	if n.PronunciationAssessment != nil {
		return *n.PronunciationAssessment
	}
	return n.azurePA
}

type azureWord struct {
	Word     string `json:"Word"`
	Offset   int64  `json:"Offset"`
	Duration int64  `json:"Duration"`
	azurePA
	PronunciationAssessment *azurePA       `json:"PronunciationAssessment"`
	Phonemes                []azurePhoneme `json:"Phonemes"`
}

func (w azureWord) assessment() azurePA {
	if w.PronunciationAssessment != nil {
		return *w.PronunciationAssessment
	}
	return w.azurePA
}

type azurePhoneme struct {
	Phoneme string `json:"Phoneme"`
	azurePA
	PronunciationAssessment *azurePA `json:"PronunciationAssessment"`
}

func (p azurePhoneme) assessment() azurePA {
	if p.PronunciationAssessment != nil {
		return *p.PronunciationAssessment
	}
	return p.azurePA
}

func normalizeErrorType(azureErrorType string) string {
	switch strings.ToLower(azureErrorType) {
	case "mispronunciation":
		return "mispronunciation"
	case "omission":
		return "omission"
	case "insertion":
		return "insertion"
	default:
		// "None" and the prosody-only types (UnexpectedBreak, Monotone, ...),
		// which Phase A does not surface.
		return "none"
	}
}

func hundredNanosToMillis(ticks int64) int {
	return int(ticks / 10_000)
}
