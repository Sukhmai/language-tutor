package videopractice

import (
	"context"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sukhmai/language-tutor/internal/db"
)

// Querier is the slice of pgx that LoadCandidates needs; *pgxpool.Pool and
// pgx.Tx both satisfy it.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Loaded is a video's candidate excerpts scored against the learner's
// current state, plus what the excerpt plan needs to size itself.
type Loaded struct {
	Candidates      []Candidate
	Language        string
	Target          string
	DurationSeconds float64
}

// LoadCandidates scores every candidate excerpt of an analyzed YouTube text
// for the learner: saved and inspected words, and the vocabulary boundary,
// all as they are right now. It is read once, when the plan is made; nothing
// on the read path calls it. A text that isn't the user's analyzed video
// returns pgx.ErrNoRows.
func LoadCandidates(ctx context.Context, q Querier, userID, textID pgtype.UUID) (Loaded, error) {
	var body, language, target string
	err := q.QueryRow(ctx, `SELECT content,language,target_language FROM texts WHERE id=$1 AND user_id=$2 AND source='youtube' AND analyzed_at IS NOT NULL`, textID, userID).Scan(&body, &language, &target)
	if err != nil {
		return Loaded{}, err
	}
	var rank int
	_ = q.QueryRow(ctx, `SELECT COALESCE(ROUND(EXP(theta))::int,0) FROM user_vocab_ability WHERE user_id=$1 AND language=$2`, userID, language).Scan(&rank)
	rows, err := q.Query(ctx, `SELECT source_start_offset,source_end_offset,token_start,token_end,source_text,translation FROM text_sentence_translations WHERE text_id=$1 ORDER BY position`, textID)
	if err != nil {
		return Loaded{}, err
	}
	defer rows.Close()
	var sentences []Sentence
	for rows.Next() {
		var s Sentence
		if err = rows.Scan(&s.Start, &s.End, &s.TokenStart, &s.TokenEnd, &s.Text, &s.Translation); err != nil {
			return Loaded{}, err
		}
		sentences = append(sentences, s)
	}
	if err = rows.Err(); err != nil {
		return Loaded{}, err
	}
	rows.Close()
	rows, err = q.Query(ctx, `SELECT t.position,t.start_offset,t.end_offset,t.pos,uw.id IS NOT NULL,vi.user_id IS NOT NULL,COALESCE(lf.rank,0),tm.start_millis,tm.end_millis FROM text_tokens t JOIN texts x ON x.id=t.text_id LEFT JOIN user_words uw ON uw.user_id=$2 AND uw.lexeme_id=t.lexeme_id LEFT JOIN video_word_inspections vi ON vi.user_id=$2 AND vi.text_id=t.text_id AND vi.token_position=t.position LEFT JOIN lexeme_frequencies lf ON lf.language=x.language AND lf.lemma=t.lemma AND lf.pos=t.pos LEFT JOIN text_token_audio_timings tm ON tm.text_token_id=t.id WHERE t.text_id=$1 ORDER BY t.position`, textID, userID)
	if err != nil {
		return Loaded{}, err
	}
	defer rows.Close()
	var tokens []Token
	for rows.Next() {
		var t Token
		var start, end pgtype.Int4
		if err = rows.Scan(&t.Position, &t.Start, &t.End, &t.POS, &t.Saved, &t.Inspected, &t.Rank, &start, &end); err != nil {
			return Loaded{}, err
		}
		if start.Valid && end.Valid {
			t.Timed = true
			t.StartMS = int(start.Int32)
			t.EndMS = int(end.Int32)
		}
		tokens = append(tokens, t)
	}
	if err = rows.Err(); err != nil {
		return Loaded{}, err
	}
	return Loaded{
		Candidates:      Candidates(body, sentences, tokens, rank),
		Language:        language,
		Target:          target,
		DurationSeconds: TextDuration(tokens),
	}, nil
}

// audioPipeline reports whether a text follows the audio pipeline (mirrors
// the API's usesAudioPipeline: only a recorded caption fallback doesn't).
func audioPipeline(row *db.Text) bool {
	return row.Source == "youtube" && row.TranscriptSource.String != "youtube_caption"
}

// planReady reports whether every input to the plan exists: sentence
// translations, and audio timings when the video has audio. Rows aligned
// before texts.audio_aligned_at existed count as aligned once they have
// token timings, as the reading view already treats them.
func planReady(ctx context.Context, qtx *db.Queries, row *db.Text) (bool, error) {
	if row.Source != "youtube" || !row.AnalyzedAt.Valid || !row.TranslatedAt.Valid {
		return false, nil
	}
	if !audioPipeline(row) || row.AudioAlignedAt.Valid {
		return true, nil
	}
	timed, err := qtx.ListTextIDsWithTokenAudioTimings(ctx, []pgtype.UUID{row.ID})
	if err != nil {
		return false, err
	}
	return len(timed) > 0, nil
}

// PlanExcerpts freezes a video's practice excerpts: it scores the candidates
// against the learner's state now, keeps the ranges they have already
// practised, fills up to ExcerptCount of the video's length, and stores the
// result. It is the last pipeline stage and is triggered by whichever of
// translation and alignment finishes second, so it is a no-op until both are
// done and after the first time it runs. It reports whether it planned.
func PlanExcerpts(ctx context.Context, pool *pgxpool.Pool, textID pgtype.UUID) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	qtx := db.New(tx)

	row, err := qtx.GetTextForExcerptPlan(ctx, textID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // deleted while queued
	}
	if err != nil {
		return false, err
	}
	if row.ExcerptsPlannedAt.Valid {
		return false, nil
	}
	if ready, err := planReady(ctx, qtx, row); err != nil || !ready {
		return false, err
	}
	loaded, err := LoadCandidates(ctx, tx, row.UserID, textID)
	if err != nil {
		return false, err
	}
	ranges, err := qtx.ListVideoSetRangesForText(ctx, db.ListVideoSetRangesForTextParams{UserID: row.UserID, TextID: textID})
	if err != nil {
		return false, err
	}
	// Newest first, so an older set on the same passage yields to a newer one.
	sort.SliceStable(ranges, func(i, j int) bool { return ranges[i].CreatedAt.Time.After(ranges[j].CreatedAt.Time) })
	pinned := make([]Candidate, 0, len(ranges))
	for _, r := range ranges {
		c := Candidate{TokenStart: r.TokenStart, TokenEnd: r.TokenEnd, Text: r.Excerpt, Translation: r.Translation}
		if r.StartMillis.Valid && r.EndMillis.Valid {
			c.HasAudio = true
			c.StartMS = int(r.StartMillis.Int32)
			c.EndMS = int(r.EndMillis.Int32)
		}
		pinned = append(pinned, c)
	}
	for _, c := range ChooseExcerpts(loaded.Candidates, pinned, ExcerptCount(loaded.DurationSeconds)) {
		arg := db.InsertVideoExcerptParams{
			TextID:      textID,
			TokenStart:  c.TokenStart,
			TokenEnd:    c.TokenEnd,
			HasAudio:    c.HasAudio,
			Text:        c.Text,
			Translation: c.Translation,
			Score:       int32(c.Score),
		}
		if c.HasAudio {
			arg.StartMillis = pgtype.Int4{Int32: int32(c.StartMS), Valid: true}
			arg.EndMillis = pgtype.Int4{Int32: int32(c.EndMS), Valid: true}
		}
		if err := qtx.InsertVideoExcerpt(ctx, arg); err != nil {
			return false, err
		}
	}
	if err := qtx.MarkTextExcerptsPlanned(ctx, textID); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// FromRows turns stored plan rows into candidates, in video order.
func FromRows(rows []*db.VideoExcerpt) []Candidate {
	out := make([]Candidate, 0, len(rows))
	for _, r := range rows {
		c := Candidate{TokenStart: r.TokenStart, TokenEnd: r.TokenEnd, Text: r.Text, Translation: r.Translation, HasAudio: r.HasAudio, Score: int(r.Score)}
		if r.HasAudio && r.StartMillis.Valid && r.EndMillis.Valid {
			c.StartMS = int(r.StartMillis.Int32)
			c.EndMS = int(r.EndMillis.Int32)
		}
		out = append(out, c)
	}
	return out
}
