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

	// The sidebar is scoped to the active course: the course is a workspace,
	// so another course's texts don't belong in this list.
	active, err := h.db.GetActiveCourse(ctx, userID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	params := db.ListThreadsParams{
		UserID:         userID,
		Language:       pgtype.Text{String: active.Language, Valid: true},
		TargetLanguage: pgtype.Text{String: active.TargetLanguage, Valid: true},
		PageSize:       pageSize + 1, // fetch one extra to determine has_next_page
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

	threads := make([]*threadv1.Thread, len(rows))
	for i, row := range rows {
		threads[i] = threadRowToProto(row, latestTextByThread[row.ID])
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
