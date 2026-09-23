package trivia

import (
	"testing"
	"time"
)

func TestFallbackCatalogIsLargeLexicalAndLeakFree(t *testing.T) {
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Questions) < 60 {
		t.Fatalf("questions=%d, want >=60", len(c.Questions))
	}
	bands := map[string]int{}
	for _, q := range c.Questions {
		bands[q.Band]++
		for _, clue := range q.Clues {
			if ContainsAnswer(clue, q.AnswerES, q.Aliases) {
				t.Fatalf("%s leaks answer in %q", q.ID, clue)
			}
		}
	}
	for _, band := range []string{"warmup", "frontier", "stretch"} {
		if bands[band] == 0 {
			t.Fatalf("missing %s questions", band)
		}
	}
}

func TestFallbackCooldowns(t *testing.T) {
	c, _ := LoadCatalog()
	pool := c.ForBand("warmup")
	history := map[string]History{}
	for _, q := range pool[1:] {
		history[q.Lemma] = History{At: time.Now(), Correct: false}
	}
	got := SelectFallback(c, "warmup", history, 1)
	if got.Lemma != pool[0].Lemma {
		t.Fatalf("selected %s, want only eligible %s", got.Lemma, pool[0].Lemma)
	}
}

func TestDifficultyTier(t *testing.T) {
	for level, want := range map[int32]string{0: "warmup", 2: "warmup", 3: "frontier", 6: "frontier", 7: "stretch"} {
		if got := Tier(level); got != want {
			t.Errorf("Tier(%d)=%s", level, got)
		}
	}
}
