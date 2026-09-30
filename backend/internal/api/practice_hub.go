package api

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	defaultPracticeSetsPage = 20
	defaultRhythmDays       = 28
	defaultTierFlowDays     = 7
	maxPracticeDiscoveries  = 3

	// practiceWeekTarget is the days/week needed to "keep" a week for the
	// hub's week-run streak. A fixed constant for now -- there is no
	// per-user settings table yet, so this isn't user-configurable.
	practiceWeekTarget      = 4
	practiceUsualDaysWindow = 14
	practiceUsualDefault    = 5
	practiceUsualMin        = 3
	practiceUsualMax        = 7
	practiceWeekRunWeeks    = 12
)

// tierName maps a width_bucket(mastery, [0.6,0.75,0.9]) index -- and -1 for a
// word's first scheduled review -- onto the shared mastery tier names.
func tierName(bucket int32) string {
	switch bucket {
	case -1:
		return "new"
	case 0:
		return "learning"
	case 1:
		return "familiar"
	case 2:
		return "strong"
	case 3:
		return "known"
	default:
		return "learning"
	}
}

// masteryBucket mirrors the SQL width_bucket(score, ARRAY[0.6,0.75,0.9]).
func masteryBucket(score float64) int32 {
	switch {
	case score >= 0.9:
		return 3
	case score >= 0.75:
		return 2
	case score >= 0.6:
		return 1
	default:
		return 0
	}
}

func tierRank(name string) int {
	switch name {
	case "new":
		return 0
	case "learning":
		return 1
	case "familiar":
		return 2
	case "strong":
		return 3
	case "known":
		return 4
	default:
		return 1
	}
}

func (h *VocabHandler) resolveAnchorTitle(ctx context.Context, userID, anchorTextID pgtype.UUID) (string, error) {
	if !anchorTextID.Valid {
		return "", nil
	}
	sources, err := h.db.GetPassageSourcesByIDs(ctx, db.GetPassageSourcesByIDsParams{
		TextIds: []pgtype.UUID{anchorTextID}, UserID: userID,
	})
	if err != nil {
		return "", err
	}
	if len(sources) > 0 {
		return passageTitle(sources[0]), nil
	}
	return "", nil
}

// PreviewPracticeSession projects the next bounded set's shape without
// composing or persisting one.
func (h *VocabHandler) PreviewPracticeSession(ctx context.Context, req *connect.Request[vocabv1.PreviewPracticeSessionRequest]) (*connect.Response[vocabv1.PreviewPracticeSessionResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	plan, rowsByID, contextByWord, err := h.computePracticePlan(ctx, userID, req.Msg.Language, 0, 0, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if len(plan.cards) == 0 {
		return connect.NewResponse(&vocabv1.PreviewPracticeSessionResponse{Available: false}), nil
	}

	resp := &vocabv1.PreviewPracticeSessionResponse{
		Available: true,
		Total:     int32(len(plan.cards)),
	}
	texts := map[pgtype.UUID]bool{}
	for _, card := range plan.cards {
		switch card.Section {
		case "warmup":
			resp.WarmupCount++
		case "focus":
			resp.FocusCount++
		case "production":
			resp.HasProduction = true
		case "transfer":
			resp.TransferCount++
		}
		resp.Items = append(resp.Items, &vocabv1.PracticeArcItem{Section: card.Section})
		row := rowsByID[card.Id]
		if row == nil {
			continue
		}
		if row.Phase == "new" {
			resp.FirstSeenCount++
		}
		if wc := contextByWord[row.UserWordID]; wc != nil && wc.TextID.Valid {
			texts[wc.TextID] = true
		}
	}
	if plan.anchorTextID.Valid {
		texts[plan.anchorTextID] = true
		title, err := h.resolveAnchorTitle(ctx, userID, plan.anchorTextID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		resp.AnchorTextId = plan.anchorTextID.String()
		resp.AnchorTitle = title
	}
	resp.PassageCount = int32(len(texts))
	return connect.NewResponse(resp), nil
}

// GetActivePracticeSession returns the resumable roster's progress without
// composing a new one.
func (h *VocabHandler) GetActivePracticeSession(ctx context.Context, req *connect.Request[vocabv1.GetActivePracticeSessionRequest]) (*connect.Response[vocabv1.GetActivePracticeSessionResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	active, ok, err := h.activePracticeSession(ctx, userID, req.Msg.Language)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if !ok {
		return connect.NewResponse(&vocabv1.GetActivePracticeSessionResponse{Active: false}), nil
	}

	resp := &vocabv1.GetActivePracticeSessionResponse{
		Active:      true,
		SessionId:   active.SessionId,
		TotalItems:  active.SessionTotal,
		AnchorTitle: active.AnchorTitle,
	}
	for _, card := range active.Cards {
		if card.Completed {
			resp.AnsweredCount++
		}
		resp.Items = append(resp.Items, &vocabv1.PracticeArcItem{
			Section: card.Section, Completed: card.Completed,
		})
	}
	return connect.NewResponse(resp), nil
}

// AbandonPracticeSession marks the active session completed so the next Begin
// composes a fresh roster.
func (h *VocabHandler) AbandonPracticeSession(ctx context.Context, req *connect.Request[vocabv1.AbandonPracticeSessionRequest]) (*connect.Response[vocabv1.AbandonPracticeSessionResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	rows, err := h.db.AbandonActivePracticeSession(ctx, db.AbandonActivePracticeSessionParams{
		UserID: userID, Language: req.Msg.Language,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&vocabv1.AbandonPracticeSessionResponse{Abandoned: rows > 0}), nil
}

func uuidOrEmpty(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return id.String()
}

func rfc3339(ts pgtype.Timestamptz) string {
	if !ts.Valid {
		return ""
	}
	return ts.Time.Format(time.RFC3339)
}

// GetPracticeSets is the rail's paginated pick list.
func (h *VocabHandler) GetPracticeSets(ctx context.Context, req *connect.Request[vocabv1.GetPracticeSetsRequest]) (*connect.Response[vocabv1.GetPracticeSetsResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	pageSize := req.Msg.PageSize
	if pageSize <= 0 {
		pageSize = defaultPracticeSetsPage
	}
	offset := req.Msg.Offset
	if offset < 0 {
		offset = 0
	}

	counts, err := h.db.GetPracticeSetCounts(ctx, db.GetPracticeSetCountsParams{UserID: userID, Language: req.Msg.Language})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	rows, err := h.db.GetPracticeSets(ctx, db.GetPracticeSetsParams{
		UserID: userID, Language: req.Msg.Language,
		Sort: req.Msg.Sort,
		Off:  offset, Lim: pageSize + 1,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	hasNext := len(rows) > int(pageSize)
	if hasNext {
		rows = rows[:pageSize]
	}

	sessionIDs := make([]pgtype.UUID, len(rows))
	for i, row := range rows {
		sessionIDs[i] = row.ID
	}
	arcItems := map[pgtype.UUID][]*vocabv1.PracticeArcItem{}
	if len(sessionIDs) > 0 {
		items, err := h.db.GetPracticeSetArcItems(ctx, sessionIDs)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		for _, it := range items {
			outcome := ""
			if it.Completed {
				if it.Outcome >= 1.0 {
					outcome = "correct"
				} else if it.Outcome >= 0 {
					outcome = "wrong"
				}
			}
			arcItems[it.SessionID] = append(arcItems[it.SessionID], &vocabv1.PracticeArcItem{
				Section: it.Section, Completed: it.Completed, Outcome: outcome,
			})
		}
	}

	resp := &vocabv1.GetPracticeSetsResponse{
		HasNextPage: hasNext,
		TotalCount:  counts,
	}
	for _, row := range rows {
		resp.Sets = append(resp.Sets, &vocabv1.PracticeSet{
			SessionId:       row.ID.String(),
			CreatedAt:       rfc3339(row.CreatedAt),
			CompletedAt:     rfc3339(row.CompletedAt),
			TotalItems:      row.TotalItems,
			AnchorTitle:     row.AnchorTitle,
			AnchorTextId:    uuidOrEmpty(row.AnchorTextID),
			MovesUp:         row.MovesUp,
			MovesDown:       row.MovesDown,
			Accuracy:        row.Accuracy,
			MedianLatencyMs: row.MedianLatencyMs,
			Items:           arcItems[row.ID],
		})
	}
	return connect.NewResponse(resp), nil
}

// GetPracticeRhythm returns one row per calendar day for the last N days,
// gaps included, so the hub's rhythm chart can render gaps as gaps.
func (h *VocabHandler) GetPracticeRhythm(ctx context.Context, req *connect.Request[vocabv1.GetPracticeRhythmRequest]) (*connect.Response[vocabv1.GetPracticeRhythmResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}
	days := int(req.Msg.Days)
	if days <= 0 {
		days = defaultRhythmDays
	}
	timezone := req.Msg.Timezone
	if timezone == "" {
		timezone = "UTC"
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid timezone"))
	}

	rows, err := h.db.GetPracticeRhythm(ctx, db.GetPracticeRhythmParams{
		UserID: userID, Language: req.Msg.Language, Timezone: timezone, Days: int32(days),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	byDate := make(map[string]*db.GetPracticeRhythmRow, len(rows))
	for _, row := range rows {
		byDate[row.Day] = row
	}

	today := time.Now().In(location)
	out := make([]*vocabv1.PracticeRhythmDay, days)
	for i := 0; i < days; i++ {
		date := today.AddDate(0, 0, -(days - 1 - i)).Format("2006-01-02")
		day := &vocabv1.PracticeRhythmDay{Date: date}
		if row, ok := byDate[date]; ok {
			day.SetCount = row.SetCount
			day.WordCount = row.WordCount
		}
		out[i] = day
	}
	return connect.NewResponse(&vocabv1.GetPracticeRhythmResponse{Days: out, Timezone: timezone}), nil
}

// GetPracticeTierFlow returns where words moved between mastery tiers over the
// last N days.
func (h *VocabHandler) GetPracticeTierFlow(ctx context.Context, req *connect.Request[vocabv1.GetPracticeTierFlowRequest]) (*connect.Response[vocabv1.GetPracticeTierFlowResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}
	days := int32(req.Msg.Days)
	if days <= 0 {
		days = defaultTierFlowDays
	}

	rows, err := h.db.GetPracticeTierFlow(ctx, db.GetPracticeTierFlowParams{
		UserID: userID, Language: req.Msg.Language, Days: days,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	resp := &vocabv1.GetPracticeTierFlowResponse{}
	for _, row := range rows {
		if row.FromBucket == row.ToBucket {
			continue
		}
		resp.Transitions = append(resp.Transitions, &vocabv1.PracticeTierTransition{
			From:  tierName(row.FromBucket),
			To:    tierName(row.ToBucket),
			Count: row.TransitionCount,
		})
		if row.ToBucket > row.FromBucket {
			resp.UpCount += row.TransitionCount
		} else {
			resp.SlippedCount += row.TransitionCount
		}
	}
	return connect.NewResponse(resp), nil
}

// GetPracticeDiscoveries derives up to three specific facts about the
// learner's own data for the "since your last set" band. The band is absent
// (no discoveries) when there is nothing new to say.
func (h *VocabHandler) GetPracticeDiscoveries(ctx context.Context, req *connect.Request[vocabv1.GetPracticeDiscoveriesRequest]) (*connect.Response[vocabv1.GetPracticeDiscoveriesResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	var sessionID pgtype.UUID
	var sessionAt time.Time
	if req.Msg.SessionId != "" {
		sessionID, err = apiutil.ParseUUID(req.Msg.SessionId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid session id"))
		}
	} else {
		recent, err := h.db.GetMostRecentPracticeSession(ctx, db.GetMostRecentPracticeSessionParams{
			UserID: userID, Language: req.Msg.Language,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return connect.NewResponse(&vocabv1.GetPracticeDiscoveriesResponse{}), nil
		}
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		sessionID = recent.ID
		if recent.CompletedAt.Valid {
			sessionAt = recent.CompletedAt.Time
		} else {
			sessionAt = recent.CreatedAt.Time
		}
	}

	events, err := h.db.GetSessionWordEvents(ctx, sessionID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Reduce the per-event stream to one record per word: its last event.
	type wordRecord struct {
		lemma      string
		status     string
		userWordID pgtype.UUID
		gapDays    int32 // interval between the two most recent scheduled reviews
		priorMax   int32 // longest earlier gap for this word (approx: prev-prev to prev)
		slipped    bool
		heldDays   int32
	}
	byWord := map[pgtype.UUID]*wordRecord{}
	order := []pgtype.UUID{}
	for _, e := range events {
		rec, ok := byWord[e.UserWordID]
		if !ok {
			rec = &wordRecord{lemma: e.Lemma, status: e.Status, userWordID: e.UserWordID}
			byWord[e.UserWordID] = rec
			order = append(order, e.UserWordID)
		}
		if e.PrevAt.Valid {
			gap := int32(e.CreatedAt.Time.Sub(e.PrevAt.Time).Hours() / 24)
			rec.gapDays = gap
			if e.PrevPrevAt.Valid {
				rec.priorMax = int32(e.PrevAt.Time.Sub(e.PrevPrevAt.Time).Hours() / 24)
				rec.heldDays = rec.priorMax
			}
		}
		if e.MasteryAfter.Valid && e.MasteryBefore != 0 {
			if masteryBucket(e.MasteryAfter.Float64) < masteryBucket(e.MasteryBefore) {
				rec.slipped = true
				if e.PrevAt.Valid {
					rec.heldDays = int32(e.CreatedAt.Time.Sub(e.PrevAt.Time).Hours() / 24)
				}
			}
		}
	}

	discoveries := []*vocabv1.PracticeDiscovery{}
	seenKind := map[string]bool{}

	// Longest gap yet: the word with the largest recall gap that also beats its
	// own previous gap.
	var longest *wordRecord
	for _, id := range order {
		rec := byWord[id]
		if rec.gapDays >= 7 && rec.gapDays > rec.priorMax {
			if longest == nil || rec.gapDays > longest.gapDays {
				longest = rec
			}
		}
	}
	if longest != nil {
		discoveries = append(discoveries, &vocabv1.PracticeDiscovery{
			Kind: "longest_gap", Lemma: longest.lemma, Metric: longest.gapDays,
			UserWordId: longest.userWordID.String(),
		})
		seenKind["longest_gap"] = true
	}

	// Slipped a tier.
	for _, id := range order {
		rec := byWord[id]
		if rec.slipped {
			discoveries = append(discoveries, &vocabv1.PracticeDiscovery{
				Kind: "slipped_tier", Lemma: rec.lemma, Metric: rec.heldDays,
				UserWordId: rec.userWordID.String(),
			})
			seenKind["slipped_tier"] = true
			break
		}
	}

	// Left the rotation: reached Known.
	for _, id := range order {
		rec := byWord[id]
		if rec.status == "known" {
			discoveries = append(discoveries, &vocabv1.PracticeDiscovery{
				Kind: "left_rotation", Lemma: rec.lemma, UserWordId: rec.userWordID.String(),
			})
			seenKind["left_rotation"] = true
			break
		}
	}

	if len(discoveries) > maxPracticeDiscoveries {
		discoveries = discoveries[:maxPracticeDiscoveries]
	}

	sinceLabel := ""
	if !sessionAt.IsZero() && len(discoveries) > 0 {
		sinceLabel = humanizeSince(time.Since(sessionAt))
	}

	return connect.NewResponse(&vocabv1.GetPracticeDiscoveriesResponse{
		Discoveries: discoveries, SinceLabel: sinceLabel,
	}), nil
}

func humanizeSince(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		n := int(d.Minutes())
		if n == 1 {
			return "1 minute ago"
		}
		return strconv.Itoa(n) + " minutes ago"
	case d < 24*time.Hour:
		n := int(d.Hours())
		if n == 1 {
			return "1 hour ago"
		}
		return strconv.Itoa(n) + " hours ago"
	default:
		n := int(d.Hours() / 24)
		if n == 1 {
			return "1 day ago"
		}
		return strconv.Itoa(n) + " days ago"
	}
}

// GetPracticeSetRecap returns a finished set's resolved word-by-word manifest
// for the /practice/<sessionId> centre column.
func (h *VocabHandler) GetPracticeSetRecap(ctx context.Context, req *connect.Request[vocabv1.GetPracticeSetRecapRequest]) (*connect.Response[vocabv1.GetPracticeSetRecapResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	sessionID, err := apiutil.ParseUUID(req.Msg.SessionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid session id"))
	}

	session, err := h.db.GetPracticeSessionByID(ctx, db.GetPracticeSessionByIDParams{ID: sessionID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return connect.NewResponse(&vocabv1.GetPracticeSetRecapResponse{Found: false}), nil
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	rows, err := h.db.GetPracticeSetRecap(ctx, db.GetPracticeSetRecapParams{SessionID: sessionID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	resp := &vocabv1.GetPracticeSetRecapResponse{
		Found:        true,
		SessionId:    session.ID.String(),
		CreatedAt:    rfc3339(session.CreatedAt),
		CompletedAt:  rfc3339(session.CompletedAt),
		TotalItems:   session.TotalItems,
		AnchorTitle:  session.AnchorTitle,
		AnchorTextId: uuidOrEmpty(session.AnchorTextID),
	}
	resp.ProductionAttempt, err = productionAttemptForRecap(ctx, h.db, sessionID, userID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if session.CompletedAt.Valid {
		resp.DurationSeconds = int32(session.CompletedAt.Time.Sub(session.CreatedAt.Time).Seconds())
	}

	for _, row := range rows {
		if row.ItemType != "review" || row.Lemma == "" {
			continue
		}
		var from, to string
		if row.MasteryBefore >= 0 {
			from = tierName(masteryBucket(row.MasteryBefore))
		} else if row.EvCount > 0 {
			from = "new" // first scheduled review -- the word was new/inferred
		} else {
			from = row.Status
		}
		if row.MasteryAfter >= 0 {
			to = tierName(masteryBucket(row.MasteryAfter))
		} else {
			to = row.Status
		}

		outcome := "wrong"
		if row.AllCorrect {
			if tierRank(to) == tierRank(from) {
				outcome = "held"
			} else {
				outcome = "correct"
			}
		}
		switch {
		case tierRank(to) > tierRank(from):
			resp.MovedCount++
		case tierRank(to) < tierRank(from):
			resp.SlippedCount++
		default:
			resp.HeldCount++
		}

		resp.Words = append(resp.Words, &vocabv1.PracticeRecapWord{
			Lemma:                row.Lemma,
			SourceTitle:          row.SourceTitle,
			StrengthFrom:         from,
			StrengthTo:           to,
			Outcome:              outcome,
			NextReviewAt:         rfc3339(row.NextReviewAt),
			UserWordId:           row.UserWordID.String(),
			Section:              row.Section,
			ExampleSentence:      row.ExampleSentence,
			ExampleSentenceStart: row.ExampleSentenceStart,
			ExampleSentenceEnd:   row.ExampleSentenceEnd,
		})
	}

	itemRows, err := h.db.GetPracticeSetReviewItems(ctx, db.GetPracticeSetReviewItemsParams{SessionID: sessionID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	for _, row := range itemRows {
		item := &vocabv1.PracticeReviewItem{
			Position:        row.Position,
			Section:         row.Section,
			ItemType:        row.ItemType,
			Lemma:           row.Lemma,
			SubmittedAnswer: row.SubmittedAnswer,
			CorrectAnswer:   row.CorrectAnswer,
			Correct:         row.Outcome >= 1.0,
			LatencyMs:       row.LatencyMs,
		}
		if id := row.UserWordID.String(); id != zeroUUIDString {
			item.UserWordId = id
		}
		// card_payload is the answer-safe ReviewCard shown to the learner;
		// rebuild the prompt from it rather than duplicating the per-mode
		// shape in SQL. Production items may carry an empty payload.
		if len(row.CardPayload) > 0 {
			card := new(vocabv1.ReviewCard)
			if err := protojson.Unmarshal(row.CardPayload, card); err == nil {
				item.Mode = card.Mode
				item.PromptBefore, item.PromptAfter, item.Options = reviewItemPrompt(card)
				// The two meaning skills carry an empty evidence target_form,
				// so correct_answer arrives blank; recover it from the payload.
				item.CorrectAnswer = reviewItemCorrectAnswer(card, row.CorrectAnswer, row.Lemma)
			}
		}
		if row.ItemType == "production" {
			item.ProductionPoints = row.ProductionPoints
			item.ProductionFeedback = row.ProductionFeedback
			item.ProductionCorrection = row.ProductionCorrection
		}
		resp.ReviewItems = append(resp.ReviewItems, item)
	}
	return connect.NewResponse(resp), nil
}

const zeroUUIDString = "00000000-0000-0000-0000-000000000000"

// reviewItemPrompt splits a persisted ReviewCard into the recap detail's
// prompt fields -- the question exactly as the learner saw it.
//   - recall shows the sentence split around the blank.
//   - recognition (multiple choice) shows the saved lemma; the learner picks
//     its meaning from options, which are English translations.
//   - typed recognition shows the English gloss; the learner types the lemma.
func reviewItemPrompt(card *vocabv1.ReviewCard) (before, after string, options []string) {
	switch card.Mode {
	case vocabv1.ReviewMode_REVIEW_MODE_RECALL:
		return card.SnippetBefore, card.SnippetAfter, nil
	case vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION:
		return card.GetWord().GetLemma(), "", card.Options
	case vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION:
		return card.PromptTranslation, "", nil
	default:
		return card.PromptTranslation, "", card.Options
	}
}

// reviewItemCorrectAnswer resolves the exercise's correct answer for the recap
// detail. The evidence row's target_form is authoritative when set, but it is
// empty for the lemma-level meaning skills, so those fall back to the payload:
// recognition is graded against the canonical English gloss, typed recognition
// against the saved lemma.
func reviewItemCorrectAnswer(card *vocabv1.ReviewCard, fromEvidence, lemma string) string {
	if fromEvidence != "" {
		return fromEvidence
	}
	switch card.GetMode() {
	case vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION:
		return card.GetPromptTranslation()
	case vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION:
		if l := card.GetWord().GetLemma(); l != "" {
			return l
		}
		return lemma
	default:
		return fromEvidence
	}
}

type productionAttemptBySessionQuerier interface {
	GetProductionAttemptBySession(context.Context, db.GetProductionAttemptBySessionParams) (*db.ProductionAttempt, error)
}

func productionAttemptForRecap(ctx context.Context, q productionAttemptBySessionQuerier, sessionID, userID pgtype.UUID) (*vocabv1.ProductionAttempt, error) {
	attempt, err := q.GetProductionAttemptBySession(ctx, db.GetProductionAttemptBySessionParams{
		SessionID: sessionID,
		UserID:    userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return productionAttemptToProto(attempt), nil
}

// GetPracticePassages lists the texts feeding the learner's sets, with a live
// known-share and the snapshot from the most recent set that touched each.
func (h *VocabHandler) GetPracticePassages(ctx context.Context, req *connect.Request[vocabv1.GetPracticePassagesRequest]) (*connect.Response[vocabv1.GetPracticePassagesResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	rows, err := h.db.GetPracticePassages(ctx, db.GetPracticePassagesParams{UserID: userID, Language: req.Msg.Language})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if len(rows) == 0 {
		return connect.NewResponse(&vocabv1.GetPracticePassagesResponse{}), nil
	}

	textIDs := make([]pgtype.UUID, len(rows))
	for i, row := range rows {
		textIDs[i] = row.TextID
	}
	shares, err := h.db.GetTextKnownShares(ctx, db.GetTextKnownSharesParams{UserID: userID, TextIds: textIDs})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	shareNow := map[pgtype.UUID]float64{}
	lexemeCounts := map[pgtype.UUID]*db.GetTextKnownSharesRow{}
	for _, s := range shares {
		lexemeCounts[s.TextID] = s
		if s.TotalLexemes > 0 {
			shareNow[s.TextID] = float64(s.KnownLexemes) / float64(s.TotalLexemes)
		}
	}

	resp := &vocabv1.GetPracticePassagesResponse{}
	for _, row := range rows {
		counts := lexemeCounts[row.TextID]
		var knownLexemesNow, totalLexemes int32
		if counts != nil {
			knownLexemesNow, totalLexemes = counts.KnownLexemes, counts.TotalLexemes
		}
		resp.Passages = append(resp.Passages, &vocabv1.PracticePassage{
			TextId:           row.TextID.String(),
			ThreadId:         row.ThreadID.String(),
			Title:            row.Title,
			KnownShareNow:    shareNow[row.TextID],
			KnownShareBefore: row.KnownShareBefore,
			SetsTouched:      row.SetsTouched,
			WordsDue:         row.WordsDue,
			KnownLexemesNow:  knownLexemesNow,
			TotalLexemes:     totalLexemes,
			WordsSaved:       row.WordsSaved,
		})
	}
	sort.SliceStable(resp.Passages, func(i, j int) bool {
		return resp.Passages[i].WordsDue > resp.Passages[j].WordsDue
	})
	return connect.NewResponse(resp), nil
}

// GetPracticeProgress backs the hub/sidebar "today + this week" widgets: the
// learner's usual daily pace, the week-run streak, and named words (moved up
// today / currently struggling).
func (h *VocabHandler) GetPracticeProgress(ctx context.Context, req *connect.Request[vocabv1.GetPracticeProgressRequest]) (*connect.Response[vocabv1.GetPracticeProgressResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}
	timezone := req.Msg.Timezone
	if timezone == "" {
		timezone = "UTC"
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid timezone"))
	}
	today := time.Now().In(location)

	// One rhythm query wide enough to cover both the 14-day pace window and
	// the 12-week run window, bucketed by day in Go from the same raw rows
	// GetPracticeRhythm itself uses -- avoids a second bespoke SQL query for
	// what is still just "set count per day".
	weekStart := mondayOf(today)
	windowStart := weekStart.AddDate(0, 0, -7*(practiceWeekRunWeeks-1))
	windowDays := int(today.Sub(windowStart).Hours()/24) + 1

	rhythmRows, err := h.db.GetPracticeRhythm(ctx, db.GetPracticeRhythmParams{
		UserID: userID, Language: req.Msg.Language, Timezone: timezone, Days: int32(windowDays),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	setCountByDate := make(map[string]int32, len(rhythmRows))
	for _, row := range rhythmRows {
		setCountByDate[row.Day] = row.SetCount
	}
	dateStr := func(t time.Time) string { return t.Format("2006-01-02") }

	excerptRows, err := h.db.GetVideoExcerptRhythm(ctx, db.GetVideoExcerptRhythmParams{
		UserID: userID, Language: req.Msg.Language, Timezone: timezone, Days: int32(windowDays),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	excerptCountByDate := make(map[string]int32, len(excerptRows))
	for _, row := range excerptRows {
		excerptCountByDate[row.Day] = row.ExcerptCount
	}

	resp := &vocabv1.GetPracticeProgressResponse{
		UsualSetsPerDay: usualSetsPerDay(setCountByDate, today, dateStr),
		WeekRun:         buildWeekRun(setCountByDate, today, weekStart, dateStr),
		ExcerptWeekRun:  buildWeekRun(excerptCountByDate, today, weekStart, dateStr),
	}

	promotions, err := h.db.GetPracticeTodayPromotions(ctx, db.GetPracticeTodayPromotionsParams{
		UserID: userID, Language: req.Msg.Language, Timezone: timezone,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	for _, row := range promotions {
		resp.TodayPromotions = append(resp.TodayPromotions, &vocabv1.PracticeWordPromotion{
			Lemma:      row.Lemma,
			UserWordId: row.UserWordID.String(),
			TextId:     uuidOrEmpty(row.TextID),
			ToTier:     tierName(row.ToBucket),
			At:         rfc3339(row.CreatedAt),
		})
	}

	struggling, err := h.db.GetPracticeStrugglingWords(ctx, db.GetPracticeStrugglingWordsParams{
		UserID: userID, Language: req.Msg.Language,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	for _, row := range struggling {
		resp.Struggling = append(resp.Struggling, &vocabv1.PracticeStrugglingWord{
			Lemma:          row.Lemma,
			UserWordId:     row.UserWordID.String(),
			TextId:         uuidOrEmpty(row.TextID),
			RecentAttempts: row.RecentAttempts,
			Misses:         row.Misses,
		})
	}

	return connect.NewResponse(resp), nil
}

// mondayOf returns midnight of the Monday on or before t, same location.
func mondayOf(t time.Time) time.Time {
	// time.Weekday: Sunday=0 .. Saturday=6. Days back to Monday: Sunday->6,
	// Monday->0, Tuesday->1, etc.
	offset := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()).AddDate(0, 0, -offset)
}

// usualSetsPerDay is the median set count over active days (set_count > 0) in
// the trailing window, clamped to a sane range, defaulting when there is no
// history yet.
func usualSetsPerDay(setCountByDate map[string]int32, today time.Time, dateStr func(time.Time) string) int32 {
	var active []int32
	for i := 0; i < practiceUsualDaysWindow; i++ {
		day := today.AddDate(0, 0, -i)
		if count := setCountByDate[dateStr(day)]; count > 0 {
			active = append(active, count)
		}
	}
	if len(active) == 0 {
		return practiceUsualDefault
	}
	sort.Slice(active, func(i, j int) bool { return active[i] < active[j] })
	mid := len(active) / 2
	var median float64
	if len(active)%2 == 0 {
		median = float64(active[mid-1]+active[mid]) / 2
	} else {
		median = float64(active[mid])
	}
	usual := int32(median + 0.5)
	if usual < practiceUsualMin {
		usual = practiceUsualMin
	}
	if usual > practiceUsualMax {
		usual = practiceUsualMax
	}
	return usual
}

// buildWeekRun buckets the daily set counts into 12 Monday-Sunday weeks
// (oldest first, ending on the current, possibly partial, week) and derives
// the kept-week streak. weeksKept is a run: consecutive kept weeks counting
// back from the most recently completed week -- it stops at the first
// unkept week, it does not just total up kept weeks in the window.
func buildWeekRun(setCountByDate map[string]int32, today, currentWeekStart time.Time, dateStr func(time.Time) string) *vocabv1.PracticeWeekRun {
	type week struct {
		start         time.Time
		daysPracticed int32
		kept          bool
		isCurrent     bool
	}
	weeks := make([]week, practiceWeekRunWeeks)
	for w := 0; w < practiceWeekRunWeeks; w++ {
		start := currentWeekStart.AddDate(0, 0, -7*(practiceWeekRunWeeks-1-w))
		isCurrent := w == practiceWeekRunWeeks-1
		lastDay := 6
		if isCurrent {
			lastDay = int(today.Sub(start).Hours() / 24)
		}
		var practiced int32
		for d := 0; d <= lastDay; d++ {
			if setCountByDate[dateStr(start.AddDate(0, 0, d))] > 0 {
				practiced++
			}
		}
		weeks[w] = week{start: start, daysPracticed: practiced, kept: practiced >= practiceWeekTarget, isCurrent: isCurrent}
	}

	var weeksKept int32
	for w := practiceWeekRunWeeks - 2; w >= 0; w-- { // skip the current (still open) week
		if !weeks[w].kept {
			break
		}
		weeksKept++
	}

	out := &vocabv1.PracticeWeekRun{
		WeeksKept:   weeksKept,
		WeekTarget:  practiceWeekTarget,
		RecentWeeks: make([]bool, practiceWeekRunWeeks),
	}
	for i, w := range weeks {
		out.RecentWeeks[i] = w.kept
	}
	current := weeks[practiceWeekRunWeeks-1]
	currentWeek := &vocabv1.PracticeCurrentWeek{DaysPracticed: current.daysPracticed}
	for d := 0; d <= int(today.Sub(current.start).Hours()/24); d++ {
		date := current.start.AddDate(0, 0, d)
		currentWeek.Days = append(currentWeek.Days, &vocabv1.PracticeWeekDay{
			Date:     dateStr(date),
			SetCount: setCountByDate[dateStr(date)],
		})
	}
	out.CurrentWeek = currentWeek
	return out
}
