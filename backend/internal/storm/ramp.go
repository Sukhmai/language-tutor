// Package storm picks the word list for a Word Storm run (frontend
// /practice/storm): a timed game where the learner translates lemmas along the
// frequency rank. The whole run is picked up front, like lichess Puzzle
// Storm's puzzle batch, so the client never waits on the network between
// words.
//
// The shape of a run is warm up, then hold. It starts on words the learner
// certainly knows (to build a streak and bank clock), climbs over a few
// words to a plateau just below their edge, and stays there, so the rest of
// the run is coin flips decided by the gaps in their own knowledge. Where the
// plateau sits relative to the edge decides what share of words they know.
// backend/scripts/storm_sim.py is the simulator these choices came from.
package storm

import (
	"math"
	"math/rand/v2"
	"sort"
	"sync"
)

// RunLength is how many words a run carries. There is deliberately no
// difficulty ceiling, so a master on a long streak must not run out of words:
// at ~3 s a word with streak bonuses the clock allows ~100, and this leaves
// room for a faster typist.
const RunLength = 250

// Unknown-level climb: with no stored estimate the ramp rises log-linearly
// to unknownEndRank over unknownWords words, then keeps the same slope, so a
// first run walks past any learner's edge and measures it.
const (
	unknownEndRank = 3000.0
	unknownWords   = 40
)

// Params shape a run's difficulty. The zero value is not useful; start from
// DefaultParams.
type Params struct {
	// LevelRank is the rank at which the learner gets ~50% right, from the
	// client's stored estimate. 0 means unknown.
	LevelRank float64
	// PlateauOffset is where the run settles, in ln(rank) relative to the
	// level: 0 is the edge, negative is easier.
	PlateauOffset float64
	// WarmupWords is how many words the climb from StartRank to the plateau
	// takes.
	WarmupWords int
	// StartRank is the rank the first word aims at.
	StartRank float64
	// Jitter is the half-width, in ln(rank), of the uniform spread around the
	// pointer.
	Jitter float64
}

// DefaultParams are the starting point for tuning by feel.
func DefaultParams() Params {
	return Params{PlateauOffset: -0.5, WarmupWords: 10, StartRank: 15, Jitter: 0.6}
}

// Clamped returns p with every field forced into a sane range. Values come
// from the client (the debug panel), so NaN and infinities fall back to the
// defaults rather than reaching the picker.
func (p Params) Clamped() Params {
	d := DefaultParams()
	level := p.LevelRank
	if math.IsNaN(level) || math.IsInf(level, 0) || level < 1 {
		level = 0
	} else {
		level = math.Min(math.Max(level, 30), 20000)
	}
	return Params{
		LevelRank:     level,
		PlateauOffset: clampFloat(p.PlateauOffset, -2.5, 0.5, d.PlateauOffset),
		WarmupWords:   int(clampFloat(float64(p.WarmupWords), 3, 80, float64(d.WarmupWords))),
		StartRank:     clampFloat(p.StartRank, 1, 300, d.StartRank),
		Jitter:        clampFloat(p.Jitter, 0, 1.5, d.Jitter),
	}
}

func clampFloat(v, lo, hi, def float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return def
	}
	return math.Min(math.Max(v, lo), hi)
}

// Word is one pool entry.
type Word struct {
	Lemma  string   `json:"lemma"`
	POS    string   `json:"pos"`
	Rank   int32    `json:"rank"`
	Senses []string `json:"senses"`
}

// pointer is the ramp's ln(rank) target for answer i, before jitter.
func (p Params) pointer(i int) float64 {
	start := math.Log(p.StartRank)
	if p.LevelRank <= 0 {
		slope := (math.Log(unknownEndRank) - start) / unknownWords
		return start + slope*float64(i)
	}
	plateau := math.Max(math.Log(p.LevelRank)+p.PlateauOffset, start)
	frac := math.Min(float64(i)/float64(p.WarmupWords), 1)
	return start + (plateau-start)*frac
}

// Pick returns up to n words from pool (which must be sorted by rank
// ascending) following the ramp in params: for answer i the target is
// pointer(i) in ln(rank) plus uniform jitter, clamped to the pool's range,
// and the pick is the unused word whose log(rank) is closest. No lemma
// repeats.
func Pick(pool []Word, n int, params Params, rng *rand.Rand) []Word {
	if n > len(pool) {
		n = len(pool)
	}
	if n <= 0 {
		return nil
	}
	p := params.Clamped()
	used := make([]bool, len(pool))
	out := make([]Word, 0, n)
	maxLog := math.Log(float64(pool[len(pool)-1].Rank))
	for i := 0; i < n; i++ {
		target := p.pointer(i) + p.Jitter*(2*rng.Float64()-1)
		target = math.Min(math.Max(target, 0), maxLog)
		idx := nearestUnused(pool, used, target)
		used[idx] = true
		out = append(out, pool[idx])
	}
	return out
}

// nearestUnused binary-searches the insertion point for logTarget and walks
// outward to the closest unused entry by log(rank).
func nearestUnused(pool []Word, used []bool, logTarget float64) int {
	at := sort.Search(len(pool), func(i int) bool { return math.Log(float64(pool[i].Rank)) >= logTarget })
	lo, hi := at-1, at
	for lo >= 0 && used[lo] {
		lo--
	}
	for hi < len(pool) && used[hi] {
		hi++
	}
	switch {
	case lo < 0:
		return hi
	case hi >= len(pool):
		return lo
	}
	if logTarget-math.Log(float64(pool[lo].Rank)) <= math.Log(float64(pool[hi].Rank))-logTarget {
		return lo
	}
	return hi
}

// PoolCache memoises each (language, target language) pool for the life of
// the process: the pool only changes when reference data is reseeded, which
// ships with a restart.
type PoolCache struct {
	mu    sync.Mutex
	pools map[[2]string][]Word
}

// Get returns the cached pool, calling load on first use. A failed or empty
// load is not cached.
func (c *PoolCache) Get(language, target string, load func() ([]Word, error)) ([]Word, error) {
	key := [2]string{language, target}
	c.mu.Lock()
	defer c.mu.Unlock()
	if p, ok := c.pools[key]; ok {
		return p, nil
	}
	p, err := load()
	if err != nil || len(p) == 0 {
		return p, err
	}
	if c.pools == nil {
		c.pools = map[[2]string][]Word{}
	}
	c.pools[key] = p
	return p, nil
}
