package text

import (
	"context"
	"errors"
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
