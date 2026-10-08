package api

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/mastery"
	"github.com/sukhmai/language-tutor/internal/videopractice"
	"github.com/sukhmai/language-tutor/internal/vocab"
)

// loadPlanInput loads what the videopractice planners need for one excerpt:
// the text body, the excerpt's sentences and content words (with the
// learner's saved word and its mastery) and a recognition distractor pool.
// It also returns the learner's saved word per token position.
func loadPlanInput(ctx context.Context, q db.DBTX, user, textID, setID pgtype.UUID, language string, chosen videopractice.Candidate) (videopractice.PlanInput, map[int32]pgtype.UUID, error) {
	in := videopractice.PlanInput{Excerpt: chosen}
	if err := q.QueryRow(ctx, `SELECT content FROM texts WHERE id=$1`, textID).Scan(&in.Body); err != nil {
		return in, nil, err
	}

	rows, err := q.Query(ctx, `SELECT source_start_offset,source_end_offset,token_start,token_end,source_text FROM text_sentence_translations WHERE text_id=$1 AND token_start >= $2 AND token_end <= $3 ORDER BY position`, textID, chosen.TokenStart, chosen.TokenEnd)
	if err != nil {
		return in, nil, err
	}
	for rows.Next() {
		var s videopractice.Sentence
		if err = rows.Scan(&s.Start, &s.End, &s.TokenStart, &s.TokenEnd, &s.Text); err != nil {
			rows.Close()
			return in, nil, err
		}
		in.Sentences = append(in.Sentences, s)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return in, nil, err
	}

	rows, err = q.Query(ctx, `SELECT position,start_offset,end_offset,surface,pos FROM text_tokens WHERE text_id=$1 AND position BETWEEN $2 AND $3 ORDER BY position`, textID, chosen.TokenStart, chosen.TokenEnd)
	if err != nil {
		return in, nil, err
	}
	for rows.Next() {
		var t videopractice.PlanToken
		if err = rows.Scan(&t.Position, &t.Start, &t.End, &t.Surface, &t.POS); err != nil {
			rows.Close()
			return in, nil, err
		}
		in.Tokens = append(in.Tokens, t)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return in, nil, err
	}

	userWords := map[int32]pgtype.UUID{}
	rows, err = q.Query(ctx, `SELECT t.position,t.start_offset,t.end_offset,t.surface,t.lemma,t.pos,COALESCE(NULLIF(t.translation,''),ls.translation,''),COALESCE(lxf.rank,lf.rank,0)::int,COALESCE(t.lexeme_id::text,''),t.alt_translations,uw.id,COALESCE(uw.status,''),COALESCE(uw.mastery_score,0),
  COALESCE((SELECT m.mastery_probability FROM word_mastery m WHERE m.user_word_id=uw.id AND m.skill=$5 AND m.target_form=''),0),
  COALESCE((SELECT m.mastery_probability FROM word_mastery m WHERE m.user_word_id=uw.id AND m.skill=$6 AND m.target_form=''),0)
FROM text_tokens t JOIN texts x ON x.id=t.text_id LEFT JOIN lexeme_senses ls ON ls.id=t.lexeme_sense_id LEFT JOIN user_words uw ON uw.user_id=$2 AND uw.lexeme_id=t.lexeme_id LEFT JOIN lemma_frequencies lf ON lf.language=x.language AND lf.lemma=t.lemma LEFT JOIN lexeme_frequencies lxf ON lxf.language=x.language AND lxf.lemma=t.lemma AND lxf.pos=t.pos
WHERE t.text_id=$1 AND t.position BETWEEN $3 AND $4 AND t.pos IN ('NOUN','VERB','ADJ','ADV') ORDER BY t.position`, textID, user, chosen.TokenStart, chosen.TokenEnd, mastery.SkillMeaningRecognition, mastery.SkillCuedRecall)
	if err != nil {
		return in, nil, err
	}
	for rows.Next() {
		var w videopractice.PlanWord
		var userWord pgtype.UUID
		if err = rows.Scan(&w.Position, &w.Start, &w.End, &w.Surface, &w.Lemma, &w.POS, &w.Translation, &w.Rank, &w.Lexeme, &w.Alternatives, &userWord, &w.Status, &w.Mastery, &w.RecognitionMastery, &w.RecallMastery); err != nil {
			rows.Close()
			return in, nil, err
		}
		w.Saved = userWord.Valid
		if userWord.Valid {
			w.UserWordID = userWord.String()
		}
		userWords[w.Position] = userWord
		in.Words = append(in.Words, w)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return in, nil, err
	}

	candidates, err := db.New(q).GetRecognitionCandidates(ctx, db.GetRecognitionCandidatesParams{Language: language, Limit: recognitionPoolLimit})
	if err != nil {
		return in, nil, err
	}
	pool := make([]vocab.DistractorCandidate, 0, len(candidates))
	for _, c := range candidates {
		pool = append(pool, vocab.DistractorCandidate{Lemma: c.Lemma, Translation: c.Translation, FrequencyRank: c.FrequencyRank, Pos: c.Pos})
	}
	in.Options = func(w videopractice.PlanWord) ([]string, bool) {
		if !usableTranslation(w.Translation) {
			return nil, false
		}
		return vocab.BuildOptions(pool, vocab.DistractorCandidate{Lemma: w.Lemma, Translation: w.Translation, FrequencyRank: w.Rank, Pos: w.POS}, distractorCount)
	}
	return in, userWords, nil
}
