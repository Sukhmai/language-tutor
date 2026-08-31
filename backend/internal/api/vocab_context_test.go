package api

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
)

func TestWordContextMatchesToken(t *testing.T) {
	lexemeID := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	context := &db.WordContext{
		LexemeID:    lexemeID,
		Snippet:     "Habló muy rápido y luego con palabras un poco cerradas, quizá.",
		StartOffset: 46,
		EndOffset:   54,
	}

	if !wordContextMatchesToken(context, &db.TextToken{Surface: "cerradas", LexemeID: lexemeID}) {
		t.Fatal("matching saved target was rejected")
	}
	if wordContextMatchesToken(context, &db.TextToken{Surface: "sé", LexemeID: lexemeID}) {
		t.Fatal("different current surface was accepted")
	}
	if wordContextMatchesToken(context, &db.TextToken{Surface: "cerradas", LexemeID: pgtype.UUID{Bytes: [16]byte{2}, Valid: true}}) {
		t.Fatal("different current lexeme was accepted")
	}
}
