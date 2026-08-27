package text

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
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
// can compare vendors without changing the text pipeline.
type AudioTranscriber interface {
	Transcribe(ctx context.Context, audioPath, language string) (*DiarizedTranscript, error)
}

type assemblyAITranscriber struct {
	apiKey string
	client *http.Client
}

func NewAssemblyAITranscriber(apiKey string) AudioTranscriber {
	// The parent job context owns the end-to-end timeout. A fixed client
	// timeout would reject a large but otherwise valid audio upload.
	return &assemblyAITranscriber{apiKey: apiKey, client: &http.Client{}}
}

func (c *assemblyAITranscriber) Transcribe(ctx context.Context, audioPath, language string) (*DiarizedTranscript, error) {
	f, err := os.Open(audioPath)
	if err != nil {
		return nil, fmt.Errorf("open audio: %w", err)
	}
	defer f.Close()

	uploadURL, err := c.upload(ctx, f)
	if err != nil {
		return nil, err
	}

	body, err := json.Marshal(map[string]any{
		"audio_url":      uploadURL,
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
	return c.poll(ctx, started.ID)
}

func (c *assemblyAITranscriber) upload(ctx context.Context, audio io.Reader) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.assemblyai.com/v2/upload", audio)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", c.apiKey)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("upload audio to AssemblyAI: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", responseError("upload audio to AssemblyAI", resp)
	}
	var uploaded struct {
		UploadURL string `json:"upload_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&uploaded); err != nil {
		return "", fmt.Errorf("decode AssemblyAI upload URL: %w", err)
	}
	if uploaded.UploadURL == "" {
		return "", fmt.Errorf("AssemblyAI response did not include an upload URL")
	}
	return uploaded.UploadURL, nil
}

func (c *assemblyAITranscriber) poll(ctx context.Context, id string) (*DiarizedTranscript, error) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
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
