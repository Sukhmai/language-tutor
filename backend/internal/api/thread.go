package api

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	threadv1 "github.com/sukhmai/language-tutor/internal/gen/thread/v1"
	"github.com/sukhmai/language-tutor/internal/gen/thread/v1/threadv1connect"
)

const previewLength = 140

type ThreadHandler struct {
	db        *db.Queries
	pool      *pgxpool.Pool
	analytics *analytics.Client
}

var _ threadv1connect.ThreadServiceHandler = (*ThreadHandler)(nil)

func (h *ThreadHandler) GetThread(ctx context.Context, req *connect.Request[threadv1.GetThreadRequest]) (*connect.Response[threadv1.GetThreadResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := apiutil.ParseUUID(req.Msg.ThreadId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid thread_id"))
	}
	row, err := h.db.GetThreadByID(ctx, db.GetThreadByIDParams{ID: id, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	var source *db.Text
	if row.Kind == "text" {
		source, err = h.db.GetSourceTextForThread(ctx, db.GetSourceTextForThreadParams{ThreadID: id, UserID: userID})
		if err != nil {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
	}
	return connect.NewResponse(&threadv1.GetThreadResponse{Thread: threadRowToProto(row, source)}), nil
}

func (h *ThreadHandler) ListThreads(ctx context.Context, req *connect.Request[threadv1.ListThreadsRequest]) (*connect.Response[threadv1.ListThreadsResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	pageSize := req.Msg.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}

	// Every language the learner has texts in; the client groups by
	// thread.language. An explicit language narrows the list.
	params := db.ListThreadsParams{
		UserID:   userID,
		PageSize: pageSize + 1, // fetch one extra to determine has_next_page
	}
	if req.Msg.Language != "" {
		params.Language = pgtype.Text{String: req.Msg.Language, Valid: true}
	}

	if req.Msg.CursorTime != "" && req.Msg.CursorId != "" {
		t, err := time.Parse(time.RFC3339, req.Msg.CursorTime)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid cursor_time"))
		}
		params.CursorTime = pgtype.Timestamptz{Time: t, Valid: true}

		cursorID, err := apiutil.ParseUUID(req.Msg.CursorId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid cursor_id"))
		}
		params.CursorID = cursorID
	}

	rows, err := h.db.ListThreads(ctx, params)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	hasNextPage := len(rows) > int(pageSize)
	if hasNextPage {
		rows = rows[:pageSize]
	}

	threadIDs := make([]pgtype.UUID, len(rows))
	for i, row := range rows {
		threadIDs[i] = row.ID
	}

	latestTextByThread := make(map[pgtype.UUID]*db.Text)
	if len(threadIDs) > 0 {
		texts, err := h.db.GetLatestTextsForThreads(ctx, threadIDs)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		for _, t := range texts {
			latestTextByThread[t.ThreadID] = t
		}
	}

	welcomeURLs := map[string]bool{}
	if urls, err := h.db.ListWelcomeVideoURLs(ctx); err == nil {
		for _, u := range urls {
			welcomeURLs[u] = true
		}
	}

	threads := make([]*threadv1.Thread, len(rows))
	for i, row := range rows {
		threads[i] = threadRowToProto(row, latestTextByThread[row.ID])
		if t := latestTextByThread[row.ID]; t != nil && t.Url.Valid {
			threads[i].IsWelcome = welcomeURLs[t.Url.String]
		}
	}

	return connect.NewResponse(&threadv1.ListThreadsResponse{
		Threads:     threads,
		HasNextPage: hasNextPage,
	}), nil
}

func threadRowToProto(row *db.Thread, latestText *db.Text) *threadv1.Thread {
	t := &threadv1.Thread{
		Id:             row.ID.String(),
		Kind:           row.Kind,
		Language:       row.Language,
		TargetLanguage: row.TargetLanguage,
		CreatedAt:      row.CreatedAt.Time.Format(time.RFC3339),
		LastActivityAt: row.LastActivityAt.Time.Format(time.RFC3339),
	}
	if row.Title.Valid {
		t.Title = row.Title.String
	}
	if row.ParentThreadID.Valid {
		t.ParentThreadId = row.ParentThreadID.String()
	}

	if latestText != nil {
		t.TextId = latestText.ID.String()
		t.Preview = truncatePreview(latestText.Content)
		t.LanguagePending = languagePending(latestText)
	}

	return t
}

func truncatePreview(content string) string {
	runes := []rune(content)
	if len(runes) <= previewLength {
		return content
	}
	return string(runes[:previewLength]) + "…"
}

// languagePending reports whether a video's language is still the submitted
// guess. The worker re-homes the text in the same transaction that stores the
// transcript, so any of these timestamps means the language is settled; a
// pending confirmation means it still isn't. Pasted text has no detection.
func languagePending(row *db.Text) bool {
	if row.Source != "youtube" {
		return false
	}
	settled := row.TranscribedAt.Valid || row.TranscriptDownloadedAt.Valid || row.AnalyzedAt.Valid
	return !settled || row.LanguageConfirmationPending
}
