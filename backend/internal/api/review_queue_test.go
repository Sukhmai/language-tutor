package api

import (
	"math/rand"
	"testing"

	"github.com/sukhmai/language-tutor/internal/db"
)

func TestShuffleReviewCardsWithRandMatchesSeededPermutation(t *testing.T) {
	cards := make([]*db.ReviewCard, 8)
	for i := range cards {
		cards[i] = &db.ReviewCard{}
	}

	want := append([]*db.ReviewCard(nil), cards...)
	wantRNG := rand.New(rand.NewSource(42))
	wantRNG.Shuffle(len(want), func(i, j int) { want[i], want[j] = want[j], want[i] })

	got := append([]*db.ReviewCard(nil), cards...)
	shuffleReviewCardsWithRand(got, rand.New(rand.NewSource(42)))

	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("card %d = %p, want %p", i, got[i], want[i])
		}
	}
}

func TestShuffleReviewCardsWithRandPreservesCards(t *testing.T) {
	cards := make([]*db.ReviewCard, 8)
	for i := range cards {
		cards[i] = &db.ReviewCard{}
	}

	seen := make(map[*db.ReviewCard]bool, len(cards))
	for _, card := range cards {
		seen[card] = true
	}

	shuffleReviewCardsWithRand(cards, rand.New(rand.NewSource(7)))
	if len(cards) != len(seen) {
		t.Fatalf("shuffle changed card count: got %d, want %d", len(cards), len(seen))
	}
	for _, card := range cards {
		if !seen[card] {
			t.Fatalf("shuffle introduced an unknown card %p", card)
		}
		delete(seen, card)
	}
	if len(seen) != 0 {
		t.Fatalf("shuffle dropped %d cards", len(seen))
	}
}
