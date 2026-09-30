package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	coursev1 "github.com/sukhmai/language-tutor/internal/gen/course/v1"
	"github.com/sukhmai/language-tutor/internal/gen/course/v1/coursev1connect"
	"github.com/sukhmai/language-tutor/internal/languages"
	"github.com/sukhmai/language-tutor/internal/welcome"
)

// CourseHandler serves the learner's course: the offered directional pairs
// and the active one. Mounted behind the required auth interceptor -- every
// RPC acts on the authenticated caller.
type CourseHandler struct {
	pool      *pgxpool.Pool
	db        *db.Queries
	analytics *analytics.Client
}

var _ coursev1connect.CourseServiceHandler = (*CourseHandler)(nil)

func (h *CourseHandler) ListSupportedCourses(ctx context.Context, _ *connect.Request[coursev1.ListSupportedCoursesRequest]) (*connect.Response[coursev1.ListSupportedCoursesResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	pairs := languages.SupportedPairs()
	courses := make([]*coursev1.Course, 0, len(pairs))
	for _, pair := range pairs {
		courses = append(courses, &coursev1.Course{Language: pair.Language, TargetLanguage: pair.TargetLanguage})
	}
	if active, err := h.db.GetActiveCourse(ctx, userID); err == nil {
		h.analytics.Capture(userID.String(), "supported courses viewed", map[string]any{
			"language": active.Language, "target_language": active.TargetLanguage,
			"supported_course_count": len(courses),
		})
	}
	return connect.NewResponse(&coursev1.ListSupportedCoursesResponse{Courses: courses}), nil
}

func (h *CourseHandler) GetActiveCourse(ctx context.Context, _ *connect.Request[coursev1.GetActiveCourseRequest]) (*connect.Response[coursev1.GetActiveCourseResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	active, err := h.db.GetActiveCourse(ctx, userID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&coursev1.GetActiveCourseResponse{Course: &coursev1.Course{
		Language: active.Language, TargetLanguage: active.TargetLanguage,
	}}), nil
}

func (h *CourseHandler) SetActiveCourse(ctx context.Context, req *connect.Request[coursev1.SetActiveCourseRequest]) (*connect.Response[coursev1.SetActiveCourseResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	captureFailure := func(stage string) {
		h.analytics.Capture(userID.String(), "course selection failed", map[string]any{
			"language": req.Msg.Language, "target_language": req.Msg.TargetLanguage, "stage": stage,
		})
	}
	if !languages.IsSupported(req.Msg.Language, req.Msg.TargetLanguage) {
		captureFailure("validation")
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported language pair"))
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		captureFailure("persist")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	qtx := h.db.WithTx(tx)
	active, err := qtx.UpsertActiveCourse(ctx, db.UpsertActiveCourseParams{
		UserID: userID, Language: req.Msg.Language, TargetLanguage: req.Msg.TargetLanguage,
	})
	if err != nil {
		captureFailure("persist")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	lesson, err := welcome.Provision(ctx, qtx, userID, active.Language, active.TargetLanguage)
	if err != nil {
		captureFailure("welcome")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := tx.Commit(ctx); err != nil {
		captureFailure("persist")
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.Capture(userID.String(), "course selected", map[string]any{
		"language": active.Language, "target_language": active.TargetLanguage,
	})
	captureWelcome(h.analytics, userID, lesson)
	return connect.NewResponse(&coursev1.SetActiveCourseResponse{Course: &coursev1.Course{
		Language: active.Language, TargetLanguage: active.TargetLanguage,
	}}), nil
}
