package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/anki"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
	"github.com/sukhmai/language-tutor/internal/mastery"
	"github.com/sukhmai/language-tutor/internal/review"
)

type ankiCandidate struct {
	lemma, pos, translation, guid string
	cardOrdinal                   int32
	card                          *anki.Card
	existing                      bool
	existingLastReview            time.Time
	reason                        string
}

func (h *VocabHandler) InspectAnkiImport(ctx context.Context, req *connect.Request[vocabv1.InspectAnkiImportRequest]) (*connect.Response[vocabv1.InspectAnkiImportResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}
	p, err := anki.Parse(req.Msg.Package)
	if err != nil {
		h.captureAnkiFailure(userID.String(), "import", req.Msg.Language, "inspect", ankiReason(err))
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out := &vocabv1.InspectAnkiImportResponse{PackageVersion: p.Version}
	for _, d := range p.Decks {
		out.Decks = append(out.Decks, &vocabv1.AnkiDeck{Id: d.ID, Name: d.Name, CardCount: int32(d.CardCount)})
	}
	for _, nt := range p.NoteTypes {
		n := &vocabv1.AnkiNoteType{Id: nt.ID, Name: nt.Name, NoteCount: int32(nt.NoteCount)}
		for _, f := range nt.Fields {
			n.Fields = append(n.Fields, &vocabv1.AnkiField{Index: int32(f.Index), Name: f.Name})
		}
		for _, t := range nt.Templates {
			n.CardTemplates = append(n.CardTemplates, &vocabv1.AnkiCardTemplate{Ordinal: int32(t.Ordinal), Name: t.Name})
		}
		out.NoteTypes = append(out.NoteTypes, n)
	}
	return connect.NewResponse(out), nil
}

func (h *VocabHandler) PreviewAnkiImport(ctx context.Context, req *connect.Request[vocabv1.PreviewAnkiImportRequest]) (*connect.Response[vocabv1.PreviewAnkiImportResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	candidates, total, err := h.prepareAnkiCandidates(ctx, userID, req.Msg.Package, req.Msg.Language, req.Msg.DeckIds, req.Msg.Mappings)
	if err != nil {
		h.captureAnkiFailure(userID.String(), "import", req.Msg.Language, "preview", ankiReason(err))
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out := &vocabv1.PreviewAnkiImportResponse{Total: int32(total)}
	for _, c := range candidates {
		action := "create"
		if c.existing {
			action = "merge"
			out.MergeCount++
		} else {
			out.CreateCount++
		}
		status := "new"
		if c.card != nil && c.card.Stability > 0 && c.card.Difficulty > 0 {
			status = "transferred"
			if c.existing && !c.existingLastReview.IsZero() && !c.card.LastReviewedAt.After(c.existingLastReview) {
				status = "local_newer"
			} else {
				out.ScheduleCount++
			}
		} else if c.card != nil && c.card.Type != 0 {
			status = "unavailable"
		}
		if len(out.Samples) < 20 {
			out.Samples = append(out.Samples, &vocabv1.AnkiImportSample{Lemma: c.lemma, Pos: c.pos, Translation: c.translation, Action: action, ScheduleStatus: status, Reason: c.reason})
		}
	}
	out.SkipCount = out.Total - out.CreateCount - out.MergeCount
	h.analytics.Capture(userID.String(), "anki import previewed", map[string]any{"language": req.Msg.Language, "format": "apkg", "total_count": out.Total, "create_count": out.CreateCount, "merge_count": out.MergeCount, "skip_count": out.SkipCount, "schedule_count": out.ScheduleCount})
	return connect.NewResponse(out), nil
}

func (h *VocabHandler) CommitAnkiImport(ctx context.Context, req *connect.Request[vocabv1.CommitAnkiImportRequest]) (*connect.Response[vocabv1.CommitAnkiImportResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	candidates, total, err := h.prepareAnkiCandidates(ctx, userID, req.Msg.Package, req.Msg.Language, req.Msg.DeckIds, req.Msg.Mappings)
	if err != nil {
		h.captureAnkiFailure(userID.String(), "import", req.Msg.Language, "commit", ankiReason(err))
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	q := h.db.WithTx(tx)
	lemmas, poses := make([]string, len(candidates)), make([]string, len(candidates))
	for i, c := range candidates {
		lemmas[i] = c.lemma
		poses[i] = c.pos
	}
	lexemes, err := q.UpsertLexemes(ctx, db.UpsertLexemesParams{Language: req.Msg.Language, Lemmas: lemmas, Poses: poses})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	lexemeByKey := map[string]pgtype.UUID{}
	for _, l := range lexemes {
		lexemeByKey[l.Lemma+"\x00"+l.Pos] = l.ID
	}
	out := &vocabv1.CommitAnkiImportResponse{SkippedCount: int32(total - len(candidates))}
	for _, c := range candidates {
		lexemeID := lexemeByKey[c.lemma+"\x00"+c.pos]
		if !lexemeID.Valid {
			out.SkippedCount++
			continue
		}
		var wordID pgtype.UUID
		var created bool
		err = tx.QueryRow(ctx, `INSERT INTO user_words (user_id,lexeme_id,language,lemma,pos,translation,translation_source) VALUES ($1,$2,$3,$4,$5,$6,'anki') ON CONFLICT (user_id,lexeme_id) DO UPDATE SET lexeme_id=user_words.lexeme_id RETURNING id,(xmax=0)`, userID, lexemeID, req.Msg.Language, c.lemma, c.pos, c.translation).Scan(&wordID, &created)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if created {
			out.CreatedCount++
		} else {
			out.MergedCount++
		}
		_, err = tx.Exec(ctx, `INSERT INTO user_word_sources (user_word_id,source,anki_note_guid,anki_card_ordinal) VALUES ($1,'anki',$2,$3) ON CONFLICT (user_word_id,source) DO UPDATE SET anki_note_guid=EXCLUDED.anki_note_guid,anki_card_ordinal=EXCLUDED.anki_card_ordinal`, wordID, c.guid, c.cardOrdinal)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if _, err = q.UpsertWordMasteryBase(ctx, db.UpsertWordMasteryBaseParams{UserWordID: wordID, Skill: mastery.SkillMeaningRecognition, TargetForm: ""}); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if _, err = q.UpsertReviewCard(ctx, db.UpsertReviewCardParams{UserWordID: wordID, Skill: "lemma_recall", TargetForm: ""}); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if c.card == nil || c.card.Stability <= 0 || c.card.Difficulty <= 0 {
			continue
		}
		due := ankiDueAt(c.card, time.Now())
		prior := ankiRetrievability(c.card, time.Now())
		strength := math.Min(10, math.Max(2, math.Sqrt(float64(c.card.Reps))))
		if created {
			_, err = tx.Exec(ctx, `UPDATE word_mastery SET provisional_probability=$2,provisional_strength=$3,mastery_probability=$2,model_version='anki-import-v1',updated_at=NOW() WHERE user_word_id=$1 AND skill='meaning_recognition' AND target_form=''`, wordID, prior, strength)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
			_, err = tx.Exec(ctx, `UPDATE user_words SET mastery_score=$2,status=$3 WHERE id=$1`, wordID, prior, review.StatusFor(prior, false))
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
		}
		mode := "recognition"
		if c.cardOrdinal > 0 {
			mode = "typed_recognition"
		}
		ct, err := tx.Exec(ctx, `UPDATE review_cards SET phase='active',next_review_at=$2,stability=$3,difficulty=$4,fsrs_state=$5,reps=$6,lapses=$7,scheduled_days=$8,last_reviewed_at=$9,next_review_mode=$10,updated_at=NOW() WHERE user_word_id=$1 AND skill='lemma_recall' AND target_form='' AND (last_reviewed_at IS NULL OR last_reviewed_at < $9)`, wordID, due, c.card.Stability, c.card.Difficulty, int16(c.card.Type), c.card.Reps, c.card.Lapses, c.card.Interval, c.card.LastReviewedAt, mode)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if ct.RowsAffected() > 0 {
			out.ScheduleCount++
			_, err = tx.Exec(ctx, `UPDATE user_words SET next_review_at=$2,next_review_mode=$3 WHERE id=$1`, wordID, due, mode)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.Capture(userID.String(), "anki import completed", map[string]any{"language": req.Msg.Language, "format": "apkg", "created_count": out.CreatedCount, "merged_count": out.MergedCount, "skipped_count": out.SkippedCount, "schedule_count": out.ScheduleCount})
	return connect.NewResponse(out), nil
}

func (h *VocabHandler) ExportAnkiPackage(ctx context.Context, req *connect.Request[vocabv1.ExportAnkiPackageRequest]) (*connect.Response[vocabv1.ExportAnkiPackageResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}
	rows, err := h.pool.Query(ctx, `SELECT uw.id::text,uw.lemma,uw.translation,uw.pos,uw.language,COALESCE(rc.phase,'new'),rc.next_review_at,rc.last_reviewed_at,COALESCE(rc.fsrs_state,0),COALESCE(rc.stability,0),COALESCE(rc.difficulty,0),COALESCE(rc.reps,0),COALESCE(rc.lapses,0),COALESCE(rc.scheduled_days,0) FROM user_words uw LEFT JOIN review_cards rc ON rc.user_word_id=uw.id AND rc.skill='lemma_recall' AND rc.target_form='' WHERE uw.user_id=$1 AND uw.language=$2 ORDER BY uw.created_at,uw.id`, userID, req.Msg.Language)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer rows.Close()
	var words []anki.ExportWord
	var scheduled int32
	for rows.Next() {
		var w anki.ExportWord
		var due, last pgtype.Timestamptz
		if err := rows.Scan(&w.ID, &w.Lemma, &w.Translation, &w.POS, &w.Language, &w.Phase, &due, &last, &w.State, &w.Stability, &w.Difficulty, &w.Reps, &w.Lapses, &w.ScheduledDays); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if due.Valid {
			w.Due = due.Time
		}
		if last.Valid {
			w.LastReview = last.Time
		}
		if w.Phase == "active" && w.Stability > 0 {
			scheduled++
		}
		words = append(words, w)
	}
	data, err := anki.Export(words, "Language Tutor - "+strings.ToUpper(req.Msg.Language), time.Now())
	if err != nil {
		h.captureAnkiFailure(userID.String(), "export", req.Msg.Language, "generate", ankiReason(err))
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.Capture(userID.String(), "anki export completed", map[string]any{"language": req.Msg.Language, "format": "apkg", "word_count": len(words), "schedule_count": scheduled})
	return connect.NewResponse(&vocabv1.ExportAnkiPackageResponse{Package: data, Filename: "language-tutor-" + req.Msg.Language + ".apkg", WordCount: int32(len(words)), ScheduleCount: scheduled}), nil
}

func (h *VocabHandler) prepareAnkiCandidates(ctx context.Context, userID pgtype.UUID, data []byte, language string, deckIDs []string, mappings []*vocabv1.AnkiNoteMapping) ([]ankiCandidate, int, error) {
	if language == "" {
		return nil, 0, errors.New("language is required")
	}
	if h.analyzer == nil {
		return nil, 0, errors.New("analyzer is unavailable")
	}
	p, err := anki.Parse(data)
	if err != nil {
		return nil, 0, err
	}
	selectedDecks := map[string]bool{}
	for _, id := range deckIDs {
		selectedDecks[id] = true
	}
	type raw struct {
		term, translation, pos, guid string
		ord                          int32
		card                         *anki.Card
	}
	var raws []raw
	total := 0
	for _, m := range mappings {
		for _, x := range p.Selected(selectedDecks, m.NoteTypeId, int(m.CardOrdinal)) {
			total++
			if m.TermField < 0 || m.TranslationField < 0 || int(m.TermField) >= len(x.Note.Fields) || int(m.TranslationField) >= len(x.Note.Fields) {
				continue
			}
			term := anki.CleanField(x.Note.Fields[m.TermField])
			tr := anki.CleanField(x.Note.Fields[m.TranslationField])
			if term == "" || tr == "" {
				continue
			}
			pos := ""
			if m.PosField != nil && *m.PosField >= 0 && int(*m.PosField) < len(x.Note.Fields) {
				pos = canonicalVocabPOS(strings.ToUpper(anki.CleanField(x.Note.Fields[*m.PosField])))
			}
			raws = append(raws, raw{term: term, translation: tr, pos: pos, guid: x.Note.GUID, ord: m.CardOrdinal, card: x.Card})
		}
	}
	var out []ankiCandidate
	for start := 0; start < len(raws); start += 250 {
		end := start + 250
		if end > len(raws) {
			end = len(raws)
		}
		var b strings.Builder
		runeOffset := 0
		offsets := make([]int, end-start)
		for i, r := range raws[start:end] {
			offsets[i] = runeOffset
			b.WriteString(r.term)
			b.WriteByte('\n')
			runeOffset += utf8.RuneCountInString(r.term) + 1
		}
		analyzed, err := h.analyzer.Analyze(ctx, b.String(), language)
		if err != nil {
			return nil, total, fmt.Errorf("analyze imported terms: %w", err)
		}
		groups := make([][]struct{ lemma, pos string }, end-start)
		for _, t := range analyzed.Tokens {
			if t.Pos == "PUNCT" {
				continue
			}
			idx := 0
			for idx+1 < len(offsets) && int(t.Start) >= offsets[idx+1] {
				idx++
			}
			groups[idx] = append(groups[idx], struct{ lemma, pos string }{strings.ToLower(t.Lemma), canonicalVocabPOS(t.Pos)})
		}
		for i, r := range raws[start:end] {
			g := groups[i]
			if len(g) != 1 {
				continue
			}
			pos := r.pos
			if pos == "" {
				pos = g[0].pos
			}
			if !validAnkiPOS(pos) {
				continue
			}
			out = append(out, ankiCandidate{lemma: g[0].lemma, pos: pos, translation: r.translation, guid: r.guid, cardOrdinal: r.ord, card: r.card})
		}
	}
	rows, err := h.pool.Query(ctx, `SELECT uw.lemma,uw.pos,rc.last_reviewed_at FROM user_words uw LEFT JOIN review_cards rc ON rc.user_word_id=uw.id AND rc.skill='lemma_recall' AND rc.target_form='' WHERE uw.user_id=$1 AND uw.language=$2`, userID, language)
	if err != nil {
		return nil, total, err
	}
	existing := map[string]time.Time{}
	for rows.Next() {
		var lemma, pos string
		var last pgtype.Timestamptz
		if err := rows.Scan(&lemma, &pos, &last); err != nil {
			rows.Close()
			return nil, total, err
		}
		existing[lemma+"\x00"+pos] = last.Time
	}
	rows.Close()
	dedup := map[string]ankiCandidate{}
	for _, c := range out {
		k := c.lemma + "\x00" + c.pos
		if old, ok := dedup[k]; ok {
			var oldReview, candidateReview time.Time
			if old.card != nil {
				oldReview = old.card.LastReviewedAt
			}
			if c.card != nil {
				candidateReview = c.card.LastReviewedAt
			}
			if !candidateReview.After(oldReview) {
				continue
			}
		}
		if last, ok := existing[k]; ok {
			c.existing = true
			c.existingLastReview = last
		}
		dedup[k] = c
	}
	out = out[:0]
	for _, c := range dedup {
		out = append(out, c)
	}
	return out, total, nil
}

func validAnkiPOS(p string) bool {
	switch p {
	case "ADJ", "ADP", "ADV", "CCONJ", "DET", "INTJ", "NOUN", "NUM", "PART", "PRON", "PROPN", "SCONJ", "VERB", "X":
		return true
	}
	return false
}
func ankiDueAt(c *anki.Card, now time.Time) time.Time {
	if !c.DueAt.IsZero() {
		return c.DueAt
	}
	if c.LastReviewedAt.IsZero() {
		return now
	}
	return c.LastReviewedAt.AddDate(0, 0, int(c.Interval))
}
func ankiRetrievability(c *anki.Card, now time.Time) float64 {
	if c.Stability <= 0 {
		return 0.35
	}
	days := now.Sub(c.LastReviewedAt).Hours() / 24
	if days < 0 {
		days = 0
	}
	decay := c.Decay
	if decay == 0 {
		decay = -0.5
	}
	factor := math.Pow(0.9, 1/decay) - 1
	return math.Max(0, math.Min(1, math.Pow(1+factor*days/c.Stability, decay)))
}
func ankiReason(err error) string {
	if strings.Contains(err.Error(), "size") {
		return "size_limit"
	}
	if strings.Contains(err.Error(), "collection") {
		return "invalid_collection"
	}
	return "invalid_package"
}
func (h *VocabHandler) captureAnkiFailure(id, direction, language, stage, reason string) {
	h.analytics.Capture(id, "anki "+direction+" failed", map[string]any{"language": language, "format": "apkg", "stage": stage, "reason": reason})
}
