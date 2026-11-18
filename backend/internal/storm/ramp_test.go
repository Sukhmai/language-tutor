package storm

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

func testPool(n int) []Word {
	pool := make([]Word, n)
	for i := range pool {
		pool[i] = Word{Lemma: fmt.Sprintf("w%d", i+1), Rank: int32(i + 1)}
	}
	return pool
}

func knownLevel(level float64) Params {
	p := DefaultParams()
	p.LevelRank = level
	return p
}

func TestPickNoRepeats(t *testing.T) {
	pool := testPool(8000)
	for _, p := range []Params{knownLevel(1700), DefaultParams()} {
		for seed := range uint64(20) {
			words := Pick(pool, RunLength, p, rand.New(rand.NewPCG(seed, 1)))
			if len(words) != RunLength {
				t.Fatalf("seed %d: got %d words", seed, len(words))
			}
			seen := map[string]bool{}
			for _, w := range words {
				if seen[w.Lemma] {
					t.Fatalf("seed %d: repeated %s", seed, w.Lemma)
				}
				seen[w.Lemma] = true
			}
		}
	}
}

// A known level warms up on easy words, then holds a band below the edge for
// the rest of the run.
func TestPickKnownLevelWarmsUpThenHolds(t *testing.T) {
	pool := testPool(9000)
	p := knownLevel(1700)
	plateau := math.Log(1700) + p.PlateauOffset
	for seed := range uint64(30) {
		words := Pick(pool, RunLength, p, rand.New(rand.NewPCG(seed, 2)))
		if r := words[0].Rank; r > 30 {
			t.Errorf("seed %d: first word rank %d, want near StartRank %v", seed, r, p.StartRank)
		}
		// Once the warmup is over every word sits near the plateau (jitter plus
		// a little nearest-unused drift).
		for i := p.WarmupWords + 2; i < 120; i++ {
			if d := math.Abs(math.Log(float64(words[i].Rank)) - plateau); d > p.Jitter+0.2 {
				t.Fatalf("seed %d: word %d rank %d is %.2f ln-units from the plateau", seed, i, words[i].Rank, d)
			}
		}
	}
}

// The warmup is varied: two runs share few of their first words.
func TestPickWarmupVaries(t *testing.T) {
	pool := testPool(9000)
	p := knownLevel(1700)
	a := Pick(pool, 12, p, rand.New(rand.NewPCG(1, 1)))
	b := Pick(pool, 12, p, rand.New(rand.NewPCG(2, 2)))
	seen := map[string]bool{}
	for _, w := range a {
		seen[w.Lemma] = true
	}
	shared := 0
	for _, w := range b {
		if seen[w.Lemma] {
			shared++
		}
	}
	if shared > 8 {
		t.Errorf("first 12 words shared %d of 12 across two runs", shared)
	}
}

// With no stored level the ramp climbs past any edge instead of holding.
func TestPickUnknownLevelKeepsClimbing(t *testing.T) {
	pool := testPool(9000)
	for seed := range uint64(20) {
		words := Pick(pool, RunLength, DefaultParams(), rand.New(rand.NewPCG(seed, 3)))
		mid, late := float64(words[40].Rank), float64(words[80].Rank)
		if mid < 1500 || mid > 6000 {
			t.Errorf("seed %d: word 40 rank %v, want ~3000", seed, mid)
		}
		if late <= mid {
			t.Errorf("seed %d: ramp stopped climbing (word 80 rank %v <= word 40 rank %v)", seed, late, mid)
		}
	}
}

func TestPickSmallPoolTakesEverything(t *testing.T) {
	pool := testPool(10)
	words := Pick(pool, RunLength, knownLevel(5), rand.New(rand.NewPCG(1, 1)))
	if len(words) != 10 {
		t.Fatalf("got %d words, want 10", len(words))
	}
}

func TestClampedSanitisesHostileInput(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	got := Params{LevelRank: nan, PlateauOffset: inf, WarmupWords: -5, StartRank: nan, Jitter: -inf}.Clamped()
	d := DefaultParams()
	if got.LevelRank != 0 || got.PlateauOffset != d.PlateauOffset || got.StartRank != d.StartRank || got.Jitter != d.Jitter {
		t.Errorf("non-finite fields not defaulted: %+v", got)
	}
	if got.WarmupWords != 3 {
		t.Errorf("WarmupWords = %d, want clamped to 3", got.WarmupWords)
	}
	high := Params{LevelRank: 1e9, PlateauOffset: 50, WarmupWords: 9999, StartRank: 1e6, Jitter: 99}.Clamped()
	if high.LevelRank != 20000 || high.PlateauOffset != 0.5 || high.WarmupWords != 80 || high.StartRank != 300 || high.Jitter != 1.5 {
		t.Errorf("upper bounds not applied: %+v", high)
	}
}

func TestPoolCacheSkipsEmptyLoads(t *testing.T) {
	var c PoolCache
	calls := 0
	load := func() ([]Word, error) { calls++; return nil, nil }
	c.Get("es", "en", load)
	c.Get("es", "en", load)
	if calls != 2 {
		t.Fatalf("empty pool was cached")
	}
	full := func() ([]Word, error) { calls++; return testPool(3), nil }
	c.Get("es", "en", full)
	c.Get("es", "en", full)
	if calls != 3 {
		t.Fatalf("full pool reloaded: %d calls", calls)
	}
}
