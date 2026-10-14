package main

import (
	"testing"

	"github.com/sukhmai/language-tutor/internal/db"
)

func tok(surface, lemma, pos, gloss string) *db.TextToken {
	return &db.TextToken{Surface: surface, Lemma: lemma, Pos: pos, Translation: gloss}
}

func TestAssessGlosses(t *testing.T) {
	good := []*db.TextToken{
		tok("word", "word", "NOUN", "Wort"), tok("save", "save", "VERB", "speichern"),
		tok("Amari", "Amari", "PROPN", "Amari"), tok(".", ".", "PUNCT", ""),
	}
	if err := assessGlosses(good).Err(); err != nil {
		t.Fatalf("good draft rejected: %v", err)
	}

	echoed := []*db.TextToken{
		tok("word", "word", "NOUN", "word"), tok("save", "save", "VERB", "Save"),
		tok("hover", "hover", "VERB", "parola"),
	}
	q := assessGlosses(echoed)
	if q.untranslated != 2 || q.Err() == nil {
		t.Fatalf("echoed glosses not caught: %+v", q)
	}

	empty := []*db.TextToken{tok("word", "word", "NOUN", ""), tok("save", "save", "VERB", "speichern")}
	if assessGlosses(empty).Err() == nil {
		t.Fatal("empty glosses not caught")
	}
}
