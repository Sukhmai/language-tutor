package api

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"connectrpc.com/connect"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/db"
	coursev1 "github.com/sukhmai/language-tutor/internal/gen/course/v1"
	userv1 "github.com/sukhmai/language-tutor/internal/gen/user/v1"
	"github.com/sukhmai/language-tutor/internal/gen/user/v1/userv1connect"
	"github.com/sukhmai/language-tutor/internal/languages"
	"github.com/sukhmai/language-tutor/internal/passkey"
	"github.com/sukhmai/language-tutor/internal/welcome"
)

type UserHandler struct {
	pool       *pgxpool.Pool
	db         *db.Queries
	analytics  *analytics.Client
	webauthn   *webauthn.WebAuthn
	challenges *passkey.Challenges
}

var _ userv1connect.UserServiceHandler = (*UserHandler)(nil)

// CreateUser creates a bare user with no linked credential. Called once per
// browser on first visit (see the frontend's hooks.server.ts) so a visitor
// can use the product as a guest before ever signing in.
func (h *UserHandler) CreateUser(ctx context.Context, req *connect.Request[userv1.CreateUserRequest]) (*connect.Response[userv1.CreateUserResponse], error) {
	language, target, courseSource := initialCourse(req.Msg.PreferredCourse)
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
	if _, err = qtx.SetNativeLanguage(ctx, db.SetNativeLanguageParams{ID: user.ID, NativeLanguage: initialNativeLanguage(req.Msg.NativeLanguage)}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	lesson, err := welcome.Provision(ctx, qtx, user.ID, language, target)
	if err != nil {
		slog.ErrorContext(ctx, "welcome provisioning failed", "language", language, "target_language", target)
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.Capture(user.ID.String(), "guest created", map[string]any{
		"has_account": false, "language": language, "target_language": target,
		"course_source": courseSource,
	})
	captureWelcome(h.analytics, user.ID, lesson)
	return connect.NewResponse(&userv1.CreateUserResponse{
		UserId: user.ID.String(),
	}), nil
}

// initialNativeLanguage validates the BFF's guess at a new guest's native
// language, falling back to English.
func initialNativeLanguage(guess string) string {
	if slices.Contains(languages.Codes(), guess) {
		return guess
	}
	return "en"
}

// initialCourse picks a new guest's course: the BFF's browser-language
// guess when it names a supported pair, otherwise the launched default.
// courseSource says which, for the "guest created" event: "inferred",
// "inferred_unsupported" (a guess outside the supported pairs), or
// "default" (no guess sent).
func initialCourse(preferred *coursev1.Course) (language, target, courseSource string) {
	if preferred == nil || preferred.Language == "" {
		return welcome.Language, welcome.TargetLanguage, "default"
	}
	if !languages.IsSupported(preferred.Language, preferred.TargetLanguage) {
		return welcome.Language, welcome.TargetLanguage, "inferred_unsupported"
	}
	return preferred.Language, preferred.TargetLanguage, "inferred"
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
		properties := map[string]any{"provider": req.Msg.Provider, "has_account": true}
		addLanguageProperties(ctx, h.db, existing.UserID, properties)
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
	// Serialize first-credential accounting with passkey registration.
	var locked pgtype.UUID
	if err := tx.QueryRow(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", targetUserID).Scan(&locked); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	googleCount, err := qtx.CountGoogleCredentialsByUser(ctx, targetUserID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	passkeyCount, err := qtx.CountPasskeysByUser(ctx, targetUserID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	becameAccount := googleCount == 0 && passkeyCount == 0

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
	properties := map[string]any{"provider": req.Msg.Provider, "has_account": true}
	addLanguageProperties(ctx, h.db, targetUserID, properties)
	if becameAccount {
		h.analytics.CaptureOnce(targetUserID.String(), "user signed up", targetUserID.String(), properties)
	} else {
		h.analytics.Capture(targetUserID.String(), "credential linked", properties)
	}
	captureWelcome(h.analytics, targetUserID, lesson)

	return connect.NewResponse(&userv1.UpsertOAuthUserResponse{
		UserId:  targetUserID.String(),
		Created: created,
	}), nil
}

// addLanguageProperties tags an auth event with the language pair analytics
// has always reported: the launched default language, glossed in the user's
// native language.
func addLanguageProperties(ctx context.Context, q *db.Queries, userID pgtype.UUID, properties map[string]any) {
	properties["language"] = welcome.Language
	properties["target_language"] = welcome.TargetLanguage
	if native, err := q.GetNativeLanguage(ctx, userID); err == nil && native != "" {
		properties["target_language"] = native
	}
}

// captureWelcome records a freshly provisioned welcome lesson. Shared by
// guest creation and OAuth sign-up, both of which provision one.
func captureWelcome(a *analytics.Client, userID pgtype.UUID, lesson *welcome.Result) {
	if lesson == nil {
		return
	}
	a.CaptureOnce(userID.String(), "welcome lesson provisioned", lesson.TextID.String(), map[string]any{
		"text_id": lesson.TextID.String(), "thread_id": lesson.ThreadID.String(),
		"lesson_version": lesson.Version, "language": lesson.Language, "target_language": lesson.TargetLanguage,
	})
}
