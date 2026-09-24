package api

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	userv1 "github.com/sukhmai/language-tutor/internal/gen/user/v1"
	"github.com/sukhmai/language-tutor/internal/gen/user/v1/userv1connect"
	"github.com/sukhmai/language-tutor/internal/languages"
	"github.com/sukhmai/language-tutor/internal/welcome"
)

type UserHandler struct {
	pool      *pgxpool.Pool
	db        *db.Queries
	analytics *analytics.Client
}

var _ userv1connect.UserServiceHandler = (*UserHandler)(nil)

// CreateUser creates a bare user with no linked credential. Called once per
// browser on first visit (see the frontend's hooks.server.ts) so a visitor
// can use the product as a guest before ever signing in.
func (h *UserHandler) CreateUser(ctx context.Context, req *connect.Request[userv1.CreateUserRequest]) (*connect.Response[userv1.CreateUserResponse], error) {
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	qtx := h.db.WithTx(tx)
	user, err := qtx.CreateUser(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if _, err = qtx.UpsertActiveCourse(ctx, db.UpsertActiveCourseParams{
		UserID: user.ID, Language: welcome.Language, TargetLanguage: welcome.TargetLanguage,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	lesson, err := welcome.Provision(ctx, qtx, user.ID, welcome.Language, welcome.TargetLanguage)
	if err != nil {
		slog.ErrorContext(ctx, "welcome provisioning failed", "language", welcome.Language, "target_language", welcome.TargetLanguage)
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.Capture(user.ID.String(), "guest created", map[string]any{
		"has_account": false, "language": welcome.Language, "target_language": welcome.TargetLanguage,
	})
	h.captureWelcome(user.ID, lesson)
	return connect.NewResponse(&userv1.CreateUserResponse{
		UserId: user.ID.String(),
	}), nil
}

// UpsertOAuthUser looks up the user linked to a given provider identity
// (type + subject). If the credential is already linked to some user, that
// user is returned as-is -- even if it differs from existing_user_id -- so
// a returning user who tries the guest flow from a new browser lands back
// on their real account (their guest session's data is simply abandoned).
// If the credential doesn't exist yet, it's attached to existing_user_id
// when provided (upgrading the caller's current guest user in place),
// otherwise a new user is created. Called by the frontend BFF after it
// completes an OAuth code exchange and fetches the provider profile; Go
// itself never talks to the provider.
func (h *UserHandler) UpsertOAuthUser(ctx context.Context, req *connect.Request[userv1.UpsertOAuthUserRequest]) (*connect.Response[userv1.UpsertOAuthUserResponse], error) {
	credType := db.CredentialType(req.Msg.Provider)

	existing, err := h.db.GetCredentialByTypeAndSub(ctx, db.GetCredentialByTypeAndSubParams{
		CredType: credType,
		Sub:      req.Msg.Subject,
	})
	if err == nil {
		properties := map[string]any{
			"provider": req.Msg.Provider, "has_account": true,
			"language": welcome.Language, "target_language": welcome.TargetLanguage,
		}
		if course, courseErr := h.db.GetActiveCourse(ctx, existing.UserID); courseErr == nil {
			properties["language"] = course.Language
			properties["target_language"] = course.TargetLanguage
		}
		h.analytics.Capture(existing.UserID.String(), "user signed in", properties)
		return connect.NewResponse(&userv1.UpsertOAuthUserResponse{
			UserId: existing.UserID.String(),
		}), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	qtx := h.db.WithTx(tx)

	var targetUserID pgtype.UUID
	created := false

	if req.Msg.ExistingUserId != "" {
		uid, err := uuid.Parse(req.Msg.ExistingUserId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid existing_user_id"))
		}
		targetUserID = pgtype.UUID{Bytes: uid, Valid: true}
	} else {
		user, err := qtx.CreateUser(ctx)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		targetUserID = user.ID
		created = true
	}
	if created {
		if _, err := qtx.UpsertActiveCourse(ctx, db.UpsertActiveCourseParams{
			UserID: targetUserID, Language: welcome.Language, TargetLanguage: welcome.TargetLanguage,
		}); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}

	_, err = qtx.CreateCredential(ctx, db.CreateCredentialParams{
		UserID:         targetUserID,
		Type:           credType,
		CredentialData: []byte(req.Msg.ProfileJson),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	var lesson *welcome.Result
	if created {
		lesson, err = welcome.Provision(ctx, qtx, targetUserID, welcome.Language, welcome.TargetLanguage)
		if err != nil {
			slog.ErrorContext(ctx, "welcome provisioning failed", "language", welcome.Language, "target_language", welcome.TargetLanguage)
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	properties := map[string]any{
		"provider": req.Msg.Provider, "has_account": true,
		"language": welcome.Language, "target_language": welcome.TargetLanguage,
	}
	if course, courseErr := h.db.GetActiveCourse(ctx, targetUserID); courseErr == nil {
		properties["language"] = course.Language
		properties["target_language"] = course.TargetLanguage
	}
	h.analytics.Capture(targetUserID.String(), "user signed up", properties)
	h.captureWelcome(targetUserID, lesson)

	return connect.NewResponse(&userv1.UpsertOAuthUserResponse{
		UserId:  targetUserID.String(),
		Created: created,
	}), nil
}

func (h *UserHandler) captureWelcome(userID pgtype.UUID, lesson *welcome.Result) {
	if lesson == nil {
		return
	}
	h.analytics.CaptureOnce(userID.String(), "welcome lesson provisioned", lesson.TextID.String(), map[string]any{
		"text_id": lesson.TextID.String(), "thread_id": lesson.ThreadID.String(),
		"lesson_version": lesson.Version, "language": lesson.Language, "target_language": lesson.TargetLanguage,
	})
}

func (h *UserHandler) ListSupportedCourses(ctx context.Context, _ *connect.Request[userv1.ListSupportedCoursesRequest]) (*connect.Response[userv1.ListSupportedCoursesResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	pairs := languages.SupportedPairs()
	courses := make([]*userv1.Course, 0, len(pairs))
	for _, pair := range pairs {
		courses = append(courses, &userv1.Course{Language: pair.Language, TargetLanguage: pair.TargetLanguage})
	}
	if active, err := h.db.GetActiveCourse(ctx, userID); err == nil {
		h.analytics.Capture(userID.String(), "supported courses viewed", map[string]any{
			"language": active.Language, "target_language": active.TargetLanguage,
			"supported_course_count": len(courses),
		})
	}
	return connect.NewResponse(&userv1.ListSupportedCoursesResponse{Courses: courses}), nil
}

func (h *UserHandler) GetActiveCourse(ctx context.Context, _ *connect.Request[userv1.GetActiveCourseRequest]) (*connect.Response[userv1.GetActiveCourseResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	active, err := h.db.GetActiveCourse(ctx, userID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&userv1.GetActiveCourseResponse{Course: &userv1.Course{
		Language: active.Language, TargetLanguage: active.TargetLanguage,
	}}), nil
}

func (h *UserHandler) SetActiveCourse(ctx context.Context, req *connect.Request[userv1.SetActiveCourseRequest]) (*connect.Response[userv1.SetActiveCourseResponse], error) {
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
	h.captureWelcome(userID, lesson)
	return connect.NewResponse(&userv1.SetActiveCourseResponse{Course: &userv1.Course{
		Language: active.Language, TargetLanguage: active.TargetLanguage,
	}}), nil
}
