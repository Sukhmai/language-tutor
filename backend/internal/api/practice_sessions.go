package api

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

type practicePlan struct {
	cards                    []*vocabv1.ReviewCard
	anchorTextID             pgtype.UUID
	productionSourceSentence string
}

// composePracticeSession gives a bounded due-first roster a small narrative
// shape without changing any card's schedule. A source is an anchor, never a
// silo: at most four cards share it and the remainder deliberately transfers
// retrieval across other material.
func composePracticeSession(cards []*vocabv1.ReviewCard, rowsByID map[string]*db.ReviewCard, contextsByWord map[pgtype.UUID]*db.WordContext, limit int) practicePlan {
	if limit <= 0 || limit > len(cards) {
		limit = len(cards)
	}
	sourceFor := func(card *vocabv1.ReviewCard) pgtype.UUID {
		row := rowsByID[card.Id]
		if row == nil {
			return pgtype.UUID{}
		}
		if wc := contextsByWord[row.UserWordID]; wc != nil {
			return wc.TextID
		}
		return pgtype.UUID{}
	}

	counts := make(map[pgtype.UUID]int)
	var anchor pgtype.UUID
	anchorCount := 0
	for _, card := range cards {
		if source := sourceFor(card); source.Valid {
			counts[source]++
			if counts[source] > anchorCount {
				anchor, anchorCount = source, counts[source]
			}
		}
	}
	if anchorCount < 2 {
		anchor = pgtype.UUID{}
	}

	selected := make(map[string]bool, limit)
	planned := make([]*vocabv1.ReviewCard, 0, limit)
	appendCard := func(card *vocabv1.ReviewCard, section string) {
		if len(planned) >= limit || selected[card.Id] {
			return
		}
		card.Section = section
		selected[card.Id] = true
		planned = append(planned, card)
	}

	// Start with known material, but keep the anchor source intact for the
	// focused movement that follows.
	for _, card := range cards {
		if len(planned) >= 2 {
			break
		}
		row := rowsByID[card.Id]
		if row == nil || row.Phase == "new" || (anchor.Valid && sourceFor(card) == anchor) {
			continue
		}
		status := card.GetWord().GetStatus()
		if status == "familiar" || status == "strong" || status == "known" {
			appendCard(card, "warmup")
		}
	}
	for _, card := range cards {
		if len(planned) >= 2 {
			break
		}
		row := rowsByID[card.Id]
		if row != nil && row.Phase != "new" && (!anchor.Valid || sourceFor(card) != anchor) {
			appendCard(card, "warmup")
		}
	}

	if anchor.Valid {
		focusCount := 0
		for _, card := range cards {
			if focusCount >= 4 || len(planned) >= limit {
				break
			}
			if sourceFor(card) == anchor {
				before := len(planned)
				appendCard(card, "focus")
				if len(planned) > before {
					focusCount++
				}
			}
		}
	}

	for _, card := range cards {
		appendCard(card, "transfer")
		if len(planned) >= limit {
			break
		}
	}

	return practicePlan{cards: planned, anchorTextID: anchor}
}

// addProductionChallenge turns one already-selected, previously encountered
// content word into a free-composition prompt. It is inserted immediately
// before transfer practice so grading runs while the learner finishes the set.
func addProductionChallenge(plan practicePlan, rowsByID map[string]*db.ReviewCard, contextsByWord map[pgtype.UUID]*db.WordContext) practicePlan {
	isContentWord := func(pos string) bool {
		switch strings.ToUpper(pos) {
		case "NOUN", "VERB", "ADJ", "ADV":
			return true
		default:
			return false
		}
	}
	var target *vocabv1.ReviewCard
	var sourceSentence string
	for pass := 0; pass < 2 && target == nil; pass++ {
		for _, card := range plan.cards {
			if pass == 0 && card.Section != "focus" {
				continue
			}
			row := rowsByID[card.Id]
			word := card.GetWord()
			if row == nil || row.Phase == "new" || word == nil || !isContentWord(word.Pos) || strings.TrimSpace(word.Translation) == "" {
				continue
			}
			wc := contextsByWord[row.UserWordID]
			if wc == nil || strings.TrimSpace(wc.Snippet) == "" {
				continue
			}
			target, sourceSentence = card, wc.Snippet
			break
		}
	}
	if target == nil {
		return plan
	}
	production := &vocabv1.ReviewCard{
		Word: target.Word, Mode: vocabv1.ReviewMode_REVIEW_MODE_PRODUCTION,
		PromptTranslation: target.Word.Translation, Section: "production",
	}
	insertAt := len(plan.cards)
	for i, card := range plan.cards {
		if card.Section == "transfer" {
			insertAt = i
			break
		}
	}
	plan.cards = append(plan.cards, nil)
	copy(plan.cards[insertAt+1:], plan.cards[insertAt:])
	plan.cards[insertAt] = production
	plan.productionSourceSentence = sourceSentence
	return plan
}

func (h *VocabHandler) activePracticeSession(ctx context.Context, userID pgtype.UUID, language string) (*vocabv1.ListDueWordsResponse, bool, error) {
	session, err := h.db.GetActivePracticeSession(ctx, db.GetActivePracticeSessionParams{UserID: userID, Language: language})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	items, err := h.db.GetPracticeSessionItems(ctx, session.ID)
	if err != nil {
		return nil, false, err
	}
	cards := make([]*vocabv1.ReviewCard, 0, len(items))
	for _, item := range items {
		card := new(vocabv1.ReviewCard)
		if err := protojson.Unmarshal(item.CardPayload, card); err != nil {
			return nil, false, err
		}
		card.PracticeSessionItemId = item.ID.String()
		card.Section = item.Section
		card.Completed = item.CompletedAt.Valid
		cards = append(cards, card)
	}
	response := &vocabv1.ListDueWordsResponse{
		Cards:        cards,
		SessionId:    session.ID.String(),
		SessionTotal: session.TotalItems,
		AnchorTitle:  session.AnchorTitle,
	}
	if session.AnchorTextID.Valid {
		response.AnchorTextId = session.AnchorTextID.String()
	}
	return response, true, nil
}

func (h *VocabHandler) persistPracticeSession(ctx context.Context, userID pgtype.UUID, language string, plan practicePlan, rowsByID map[string]*db.ReviewCard, contextByWord map[pgtype.UUID]*db.WordContext) (*vocabv1.ListDueWordsResponse, error) {
	anchorTitle := ""
	if plan.anchorTextID.Valid {
		sources, err := h.db.GetPassageSourcesByIDs(ctx, db.GetPassageSourcesByIDsParams{TextIds: []pgtype.UUID{plan.anchorTextID}, UserID: userID})
		if err != nil {
			return nil, err
		}
		if len(sources) > 0 {
			anchorTitle = passageTitle(sources[0])
		}
	}

	// Snapshot the learner's known-share of every source passage this set draws
	// from, so the hub can later render "72% -> 77% known" as a delta. Computed
	// before the tx because it is a read.
	passageShareBefore := map[pgtype.UUID]float64{}
	for _, card := range plan.cards {
		row := rowsByID[card.Id]
		if row == nil {
			continue
		}
		if wc := contextByWord[row.UserWordID]; wc != nil && wc.TextID.Valid {
			passageShareBefore[wc.TextID] = 0
		}
	}
	if plan.anchorTextID.Valid {
		passageShareBefore[plan.anchorTextID] = 0
	}
	if len(passageShareBefore) > 0 {
		textIDs := make([]pgtype.UUID, 0, len(passageShareBefore))
		for id := range passageShareBefore {
			textIDs = append(textIDs, id)
		}
		shares, err := h.db.GetTextKnownShares(ctx, db.GetTextKnownSharesParams{UserID: userID, TextIds: textIDs})
		if err != nil {
			return nil, err
		}
		for _, s := range shares {
			if s.TotalLexemes > 0 {
				passageShareBefore[s.TextID] = float64(s.KnownLexemes) / float64(s.TotalLexemes)
			}
		}
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	qtx := h.db.WithTx(tx)
	session, err := qtx.CreatePracticeSession(ctx, db.CreatePracticeSessionParams{
		UserID: userID, Language: language, AnchorTextID: plan.anchorTextID,
		AnchorTitle: anchorTitle, TotalItems: int32(len(plan.cards)),
	})
	if err != nil {
		return nil, err
	}
	for position, card := range plan.cards {
		var reviewCardID, productionAttemptID pgtype.UUID
		itemType := "review"
		wasNew := false
		if card.Mode == vocabv1.ReviewMode_REVIEW_MODE_PRODUCTION {
			userWordID, err := apiutil.ParseUUID(card.GetWord().GetId())
			if err != nil {
				return nil, errors.New("production target word id is invalid")
			}
			attempt, err := qtx.CreateProductionAttempt(ctx, db.CreateProductionAttemptParams{
				SessionID: session.ID, UserID: userID, UserWordID: userWordID,
				Language: language, TargetLemma: card.GetWord().GetLemma(),
				TargetTranslation: card.PromptTranslation,
				SourceSentence:    plan.productionSourceSentence,
			})
			if err != nil {
				return nil, err
			}
			productionAttemptID = attempt.ID
			card.ProductionAttemptId = attempt.ID.String()
			itemType = "production"
		} else {
			row := rowsByID[card.Id]
			if row == nil {
				return nil, errors.New("practice card row missing")
			}
			reviewCardID = row.ID
			wasNew = row.Phase == "new"
		}
		payload, err := protojson.Marshal(card)
		if err != nil {
			return nil, err
		}
		item, err := qtx.CreatePracticeSessionItem(ctx, db.CreatePracticeSessionItemParams{
			SessionID: session.ID, Position: int32(position), ReviewCardID: reviewCardID,
			Section: card.Section, WasNew: wasNew, CardPayload: payload,
			ItemType: itemType, ProductionAttemptID: productionAttemptID,
		})
		if err != nil {
			return nil, err
		}
		card.PracticeSessionItemId = item.ID.String()
	}
	for textID, share := range passageShareBefore {
		if err := qtx.CreatePracticeSessionPassage(ctx, db.CreatePracticeSessionPassageParams{
			SessionID: session.ID, TextID: textID, KnownShareBefore: share,
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	h.analytics.Capture(userID.String(), "practice session started", map[string]any{
		"practice_session_id": session.ID.String(), "language": language,
		"target_language": session.TargetLanguage,
		"total_items":     session.TotalItems, "has_anchor_text": plan.anchorTextID.Valid,
	})
	response := &vocabv1.ListDueWordsResponse{
		Cards: plan.cards, SessionId: session.ID.String(), SessionTotal: session.TotalItems,
		AnchorTitle: anchorTitle,
	}
	if plan.anchorTextID.Valid {
		response.AnchorTextId = plan.anchorTextID.String()
	}
	return response, nil
}

func parseOptionalUUID(value string) (pgtype.UUID, error) {
	if value == "" {
		return pgtype.UUID{}, nil
	}
	return apiutil.ParseUUID(value)
}
