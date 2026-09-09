package text

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// TranscriptTurn is one uninterrupted, timestamped stretch of speech.
// Speaker is deliberately an anonymous, provider-assigned ordinal.
type TranscriptTurn struct {
	Speaker    int
	StartMilli int
	EndMilli   int
	Confidence float64
	Text       string
}

// TranscriptWord is a provider-timed spoken word. It is retained verbatim as
// alignment evidence; analyzed text tokens are derived separately later.
type TranscriptWord struct {
	Surface    string
	StartMilli int
	EndMilli   int
	Confidence float64
	Speaker    int
}

type DiarizedTranscript struct {
	Provider string
	Model    string
	Turns    []TranscriptTurn
	Words    []TranscriptWord
}

// AudioTranscriber is intentionally provider-neutral so quality benchmarks
// can compare vendors without changing the text pipeline. audioURL must be a
// short-lived, provider-readable URL for the already-persisted source audio.
type AudioTranscriber interface {
	Transcribe(ctx context.Context, audioURL, language string) (*DiarizedTranscript, error)
}

type assemblyAITranscriber struct {
	apiKey string
	client *http.Client
}

func NewAssemblyAITranscriber(apiKey string) AudioTranscriber {
	// The parent job context owns the end-to-end timeout. A fixed client
	// timeout would reject a long but otherwise valid transcription job.
	return &assemblyAITranscriber{apiKey: apiKey, client: &http.Client{}}
}

func (c *assemblyAITranscriber) Transcribe(ctx context.Context, audioURL, language string) (*DiarizedTranscript, error) {
	startedAt := time.Now()
	body, err := json.Marshal(map[string]any{
		"audio_url":      audioURL,
		"language_code":  language,
		"speaker_labels": true,
		"speech_models":  []string{"universal-3-5-pro"},
	})
	if err != nil {
		return nil, fmt.Errorf("encode AssemblyAI request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.assemblyai.com/v2/transcript", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("start AssemblyAI transcript: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, responseError("start AssemblyAI transcript", resp)
	}
	var started struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&started); err != nil {
		return nil, fmt.Errorf("decode AssemblyAI transcript ID: %w", err)
	}
	if started.ID == "" {
		return nil, fmt.Errorf("AssemblyAI response did not include a transcript ID")
	}
	slog.Info("AssemblyAI transcript submitted", "transcript_id", started.ID, "submit_duration_ms", time.Since(startedAt).Milliseconds())
	return c.poll(ctx, started.ID, startedAt)
}

func (c *assemblyAITranscriber) poll(ctx context.Context, id string, startedAt time.Time) (*DiarizedTranscript, error) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	lastStatus := ""
	statusStartedAt := startedAt
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.assemblyai.com/v2/transcript/"+id, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", c.apiKey)
		resp, err := c.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("poll AssemblyAI transcript: %w", err)
		}
		if resp.StatusCode/100 != 2 {
			err = responseError("poll AssemblyAI transcript", resp)
			resp.Body.Close()
			return nil, err
		}
		var result struct {
			Status     string `json:"status"`
			Error      string `json:"error"`
			Utterances []struct {
				Speaker    string  `json:"speaker"`
				Start      int     `json:"start"`
				End        int     `json:"end"`
				Confidence float64 `json:"confidence"`
				Text       string  `json:"text"`
			} `json:"utterances"`
			Words []struct {
				Text       string  `json:"text"`
				Start      int     `json:"start"`
				End        int     `json:"end"`
				Confidence float64 `json:"confidence"`
				Speaker    string  `json:"speaker"`
			} `json:"words"`
		}
		err = json.NewDecoder(resp.Body).Decode(&result)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("decode AssemblyAI transcript: %w", err)
		}
		if result.Status != lastStatus {
			now := time.Now()
			if lastStatus != "" {
				slog.Info("AssemblyAI transcript status changed", "transcript_id", id, "from", lastStatus, "to", result.Status, "previous_status_duration_ms", now.Sub(statusStartedAt).Milliseconds(), "total_duration_ms", now.Sub(startedAt).Milliseconds())
			}
			lastStatus = result.Status
			statusStartedAt = now
		}
		switch result.Status {
		case "completed":
			turns := make([]TranscriptTurn, 0, len(result.Utterances))
			speakers := map[string]int{}
			for _, u := range result.Utterances {
				if u.Text == "" {
					continue
				}
				ordinal, ok := speakers[u.Speaker]
				if !ok {
					ordinal = len(speakers) + 1
					speakers[u.Speaker] = ordinal
				}
				turns = append(turns, TranscriptTurn{Speaker: ordinal, StartMilli: u.Start, EndMilli: u.End, Confidence: u.Confidence, Text: u.Text})
			}
			if len(turns) == 0 {
				return nil, fmt.Errorf("AssemblyAI returned no diarized utterances")
			}
			words := make([]TranscriptWord, 0, len(result.Words))
			for _, word := range result.Words {
				if word.Text == "" {
					continue
				}
				words = append(words, TranscriptWord{
					Surface: word.Text, StartMilli: word.Start, EndMilli: word.End, Confidence: word.Confidence,
					Speaker: speakers[word.Speaker],
				})
			}
			if len(words) == 0 {
				return nil, fmt.Errorf("AssemblyAI returned no word timestamps")
			}
			slog.Info("AssemblyAI transcript completed", "transcript_id", id, "total_duration_ms", time.Since(startedAt).Milliseconds(), "turns", len(turns), "words", len(words))
			return &DiarizedTranscript{Provider: "assemblyai", Model: "universal-3-5-pro", Turns: turns, Words: words}, nil
		case "error":
			return nil, fmt.Errorf("AssemblyAI transcription failed: %s", result.Error)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func responseError(prefix string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return fmt.Errorf("%s: HTTP %d: %s", prefix, resp.StatusCode, string(body))
}
