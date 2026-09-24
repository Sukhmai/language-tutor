package vocab

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/mastery"
)

// EnsureSavedLexeme is the shared, idempotent core of every save surface.
// It intentionally creates no word_context: only an observed learner text may
// claim one. Callers own their surrounding transaction and analytics.
func EnsureSavedLexeme(ctx context.Context, q *db.Queries, userID, lexemeID, senseID pgtype.UUID, targetLanguage string) (*db.UserWord, error) {
	word, err := q.UpsertUserWord(ctx, db.UpsertUserWordParams{
		UserID: userID, LexemeID: lexemeID, LexemeSenseID: senseID, TargetLanguage: targetLanguage,
	})
	if err != nil {
		return nil, err
	}
	if _, err = q.UpsertWordMasteryBase(ctx, db.UpsertWordMasteryBaseParams{UserWordID: word.ID, Skill: mastery.SkillMeaningRecognition, TargetForm: ""}); err != nil {
		return nil, err
	}
	if _, err = q.UpsertReviewCard(ctx, db.UpsertReviewCardParams{UserWordID: word.ID, Skill: "lemma_recall", TargetForm: ""}); err != nil {
		return nil, err
	}
	return word, nil
}
