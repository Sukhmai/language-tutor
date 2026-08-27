package text

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func batchesOf(counts ...int) []translateBatch {
	batches := make([]translateBatch, 0, len(counts))
	next := int32(0)
	for _, n := range counts {
		tokens := make([]TranslateToken, n)
		for i := range tokens {
			tokens[i] = TranslateToken{Position: next, Surface: "x", Lemma: "x", Pos: "NOUN"}
			next++
		}
		batches = append(batches, translateBatch{kind: batchDictionary, tokens: tokens})
	}
	return batches
}

func glossBatch(batch translateBatch) map[int32]TokenTranslation {
	out := make(map[int32]TokenTranslation, len(batch.tokens))
	for _, tok := range batch.tokens {
		out[tok.Position] = TokenTranslation{Primary: "gloss"}
	}
	return out
}

func TestTranslateBatchesRespectsTheConcurrencyCap(t *testing.T) {
	const limit = 3
	var inFlight, peak atomic.Int32
	release := make(chan struct{})

	// Every batch parks until released, so if more than `limit` goroutines
	// could hold the semaphore at once, peak would record it.
	run := func(ctx context.Context, batch translateBatch) (map[int32]TokenTranslation, error) {
		now := inFlight.Add(1)
		for {
			was := peak.Load()
			if now <= was || peak.CompareAndSwap(was, now) {
				break
			}
		}
		<-release
		inFlight.Add(-1)
		return glossBatch(batch), nil
	}

	batches := batchesOf(2, 2, 2, 2, 2, 2, 2, 2)
	done := make(chan map[int32]TokenTranslation, 1)
	go func() {
		got, err := translateBatches(context.Background(), batches, make(chan struct{}, limit), run, nil)
		if err != nil {
			t.Error(err)
		}
		done <- got
	}()

	close(release)
	got := <-done

	if peak.Load() > limit {
		t.Fatalf("peak concurrency = %d, want at most %d", peak.Load(), limit)
	}
	if len(got) != 16 {
		t.Fatalf("merged %d translations, want 16", len(got))
	}
}

func TestTranslateBatchesKeepsSiblingsWhenOneFails(t *testing.T) {
	run := func(ctx context.Context, batch translateBatch) (map[int32]TokenTranslation, error) {
		if batch.tokens[0].Position == 2 {
			return nil, errors.New("boom")
		}
		return glossBatch(batch), nil
	}

	var mu sync.Mutex
	emitted := 0
	onChunk := func(chunk map[int32]TokenTranslation) {
		mu.Lock()
		defer mu.Unlock()
		emitted += len(chunk)
	}

	got, err := translateBatches(context.Background(), batchesOf(2, 2, 2), make(chan struct{}, 4), run, onChunk)
	if err != nil {
		t.Fatalf("one failing batch should not fail the call: %v", err)
	}
	// Positions 0,1 and 4,5 survive; the middle batch's 2,3 fall back to the
	// dictionary gloss the analyzer already wrote.
	if len(got) != 4 {
		t.Fatalf("merged %d translations, want 4", len(got))
	}
	if _, ok := got[2]; ok {
		t.Fatal("failed batch should contribute no translations")
	}
	if emitted != 4 {
		t.Fatalf("onChunk saw %d translations, want 4", emitted)
	}
}

func TestTranslateBatchesErrorsWhenEveryBatchFails(t *testing.T) {
	run := func(ctx context.Context, batch translateBatch) (map[int32]TokenTranslation, error) {
		return nil, errors.New("outage")
	}
	if _, err := translateBatches(context.Background(), batchesOf(2, 2), make(chan struct{}, 4), run, nil); err == nil {
		t.Fatal("a total outage must surface so the job's retry budget applies")
	}
}

func TestTranslateBatchesSerializesOnChunk(t *testing.T) {
	var concurrent, peak atomic.Int32
	run := func(ctx context.Context, batch translateBatch) (map[int32]TokenTranslation, error) {
		return glossBatch(batch), nil
	}
	onChunk := func(chunk map[int32]TokenTranslation) {
		now := concurrent.Add(1)
		for {
			was := peak.Load()
			if now <= was || peak.CompareAndSwap(was, now) {
				break
			}
		}
		concurrent.Add(-1)
	}

	if _, err := translateBatches(context.Background(), batchesOf(1, 1, 1, 1, 1, 1, 1, 1), make(chan struct{}, 8), run, onChunk); err != nil {
		t.Fatal(err)
	}
	// The caller persists from this callback, so it must never see two
	// batches at once.
	if peak.Load() > 1 {
		t.Fatalf("onChunk ran %d-way concurrent, want serialized", peak.Load())
	}
}

func TestContextBatchesBoundAndDeduplicateLocalContext(t *testing.T) {
	// Twenty local windows, five ambiguous tokens each. This represents a
	// transcript whose full 6,000-rune body used to be sent once for each of
	// the two 50-token requests.
	const fullDocumentRunes = 6000
	tokens := make([]TranslateToken, 0, 100)
	for contextID := 0; contextID < 20; contextID++ {
		window := strings.Repeat(string(rune('a'+contextID)), 60)
		for i := 0; i < 5; i++ {
			tokens = append(tokens, TranslateToken{
				Position: int32(len(tokens)), Surface: "x", Lemma: "x", Pos: "NOUN", Context: window,
			})
		}
	}

	batches := contextBatches(batchDictionary, tokens, translateChunkSize)
	if len(batches) != 2 {
		t.Fatalf("batches = %d, want 2", len(batches))
	}

	localRunes := 0
	for _, batch := range batches {
		if len(batch.tokens) != translateChunkSize {
			t.Fatalf("batch token count = %d, want %d", len(batch.tokens), translateChunkSize)
		}
		for _, window := range batch.contexts {
			localRunes += len([]rune(window))
		}
	}
	oldRunes := fullDocumentRunes * len(batches)
	if localRunes != 1200 {
		t.Fatalf("local context runes = %d, want 1200", localRunes)
	}
	if avoided := oldRunes - localRunes; avoided != 10800 {
		t.Fatalf("avoided context runes = %d, want 10800", avoided)
	}
}

func TestShortSourceKeepsFullDocumentBatches(t *testing.T) {
	// The source is shorter than the overlapping local windows. The former
	// two-request full-document shape is cheaper than splitting contexts into
	// multiple bounded local-window requests.
	content := strings.Repeat("x", 1038)
	dictTokens := make([]TranslateToken, 49)
	for i := range dictTokens {
		dictTokens[i] = TranslateToken{
			Position: int32(i), Surface: "x", Lemma: "x", Pos: "NOUN",
			Context: strings.Repeat(string(rune('a'+i/10)), 600),
		}
	}
	gapTokens := make([]TranslateToken, 14)
	for i := range gapTokens {
		gapTokens[i] = TranslateToken{
			Position: int32(49 + i), Surface: "x", Lemma: "x", Pos: "NOUN",
			Context: strings.Repeat(string(rune('f'+i/4)), 600),
		}
	}

	local := append(contextBatches(batchDictionary, dictTokens, translateChunkSize),
		contextBatches(batchGap, gapTokens, translateGapChunkSize)...)
	full := append(fullDocumentBatches(batchDictionary, dictTokens, translateChunkSize, content),
		fullDocumentBatches(batchGap, gapTokens, translateGapChunkSize, content)...)
	selected, mode := selectTranslationBatches(local, full)
	if mode != "full_document" {
		t.Fatalf("context mode = %q, want full_document", mode)
	}
	if len(selected) != 2 || !selected[0].fullDocument || !selected[1].fullDocument {
		t.Fatalf("full-document fallback = %#v, want two full-document batches", selected)
	}
}
