package text

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestTranslateSentenceChunkWithFallbackSplitsInvalidResponse(t *testing.T) {
	request := sentenceBatchRequest{
		ContextBefore: "before",
		Sentences: []sentenceTranslationItem{
			{I: 0, Source: "first"},
			{I: 1, Source: "second"},
			{I: 2, Source: "third"},
			{I: 3, Source: "fourth"},
		},
		ContextAfter: "after",
	}
	var calls []sentenceBatchRequest
	got, err := translateSentenceChunkWithFallback(context.Background(), request, func(_ context.Context, batch sentenceBatchRequest) (map[int32]SentenceResult, error) {
		calls = append(calls, batch)
		if len(batch.Sentences) > 1 {
			return nil, fmt.Errorf("%w: malformed JSON", errInvalidSentenceResponse)
		}
		return map[int32]SentenceResult{batch.Sentences[0].I: {Translation: batch.Sentences[0].Source}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || len(calls) != 7 {
		t.Fatalf("got %d translations from %d calls, want 4 from 7", len(got), len(calls))
	}
	for i, sentence := range request.Sentences {
		if got[sentence.I].Translation != sentence.Source {
			t.Errorf("sentence %d = %#v", i, got[sentence.I])
		}
	}
	if calls[1].ContextBefore != "before" || calls[1].ContextAfter != "third" ||
		calls[4].ContextBefore != "second" || calls[4].ContextAfter != "after" {
		t.Errorf("split contexts: left=%#v right=%#v", calls[1], calls[4])
	}
}

func TestTranslateSentenceChunkWithFallbackDoesNotSplitTransportError(t *testing.T) {
	want := errors.New("provider unavailable")
	calls := 0
	_, err := translateSentenceChunkWithFallback(context.Background(), sentenceBatchRequest{
		Sentences: []sentenceTranslationItem{{I: 0}, {I: 1}},
	}, func(context.Context, sentenceBatchRequest) (map[int32]SentenceResult, error) {
		calls++
		return nil, want
	})
	if !errors.Is(err, want) || calls != 1 {
		t.Fatalf("error = %v, calls = %d; want original error from one call", err, calls)
	}
}

func TestTranslateSentenceChunkWithFallbackStopsAtOneSentence(t *testing.T) {
	want := fmt.Errorf("%w: malformed JSON", errInvalidSentenceResponse)
	calls := 0
	_, err := translateSentenceChunkWithFallback(context.Background(), sentenceBatchRequest{
		Sentences: []sentenceTranslationItem{{I: 0}},
	}, func(context.Context, sentenceBatchRequest) (map[int32]SentenceResult, error) {
		calls++
		return nil, want
	})
	if !errors.Is(err, errInvalidSentenceResponse) || calls != 1 {
		t.Fatalf("error = %v, calls = %d; want invalid response from one call", err, calls)
	}
}
