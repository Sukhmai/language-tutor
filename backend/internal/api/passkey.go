package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	userv1 "github.com/sukhmai/language-tutor/internal/gen/user/v1"
	"github.com/sukhmai/language-tutor/internal/gen/user/v1/userv1connect"
	"github.com/sukhmai/language-tutor/internal/passkey"
)

type passkeyUser struct {
	id          []byte
	credentials []webauthn.Credential
}

func (u *passkeyUser) WebAuthnID() []byte                         { return u.id }
func (u *passkeyUser) WebAuthnName() string                       { return uuid.Must(uuid.FromBytes(u.id)).String() }
func (u *passkeyUser) WebAuthnDisplayName() string                { return "Amari learner" }
func (u *passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

type passkeySession struct {
	UserID string               `json:"user_id,omitempty"`
	Data   webauthn.SessionData `json:"data"`
}

type PasskeyAccountHandler struct {
	pool       *pgxpool.Pool
	db         *db.Queries
	webauthn   *webauthn.WebAuthn
	challenges *passkey.Challenges
	analytics  *analytics.Client
}

var _ userv1connect.PasskeyAccountServiceHandler = (*PasskeyAccountHandler)(nil)

func (h *PasskeyAccountHandler) BeginPasskeyRegistration(ctx context.Context, _ *connect.Request[userv1.BeginPasskeyRegistrationRequest]) (*connect.Response[userv1.BeginPasskeyRegistrationResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.db.ListPasskeysByUser(ctx, uid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	creds := make([]webauthn.Credential, 0, len(rows))
	for _, row := range rows {
		var c webauthn.Credential
		if err := json.Unmarshal(row.CredentialData, &c); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		creds = append(creds, c)
	}
	user := &passkeyUser{id: uid.Bytes[:], credentials: creds}
	options, session, err := h.webauthn.BeginRegistration(user,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationRequired,
		}),
		webauthn.WithExclusions(webauthn.Credentials(creds).CredentialDescriptors()))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	optionsJSON, err := json.Marshal(options.Response)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	sessionJSON, err := json.Marshal(passkeySession{UserID: uid.String(), Data: *session})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	token, err := h.challenges.Save(ctx, "register", sessionJSON)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(&userv1.BeginPasskeyRegistrationResponse{OptionsJson: string(optionsJSON), SessionToken: token}), nil
}

func (h *PasskeyAccountHandler) FinishPasskeyRegistration(ctx context.Context, req *connect.Request[userv1.FinishPasskeyRegistrationRequest]) (response *connect.Response[userv1.FinishPasskeyRegistrationResponse], resultErr error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	failureStage := "validation"
	defer func() {
		if resultErr != nil {
			props := passkeyEventProperties(ctx, h.db, uid)
			props["stage"] = failureStage
			h.analytics.Capture(uid.String(), "passkey registration failed", props)
		}
	}()
	if len(req.Msg.AttestationJson) == 0 || len(req.Msg.AttestationJson) > 64<<10 || !validChallengeToken(req.Msg.SessionToken) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid registration response"))
	}
	failureStage = "challenge"
	raw, err := h.challenges.Take(ctx, "register", req.Msg.SessionToken)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("registration challenge expired or used"))
	}
	var session passkeySession
	if err := json.Unmarshal(raw, &session); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if session.UserID != uid.String() {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("registration belongs to another user"))
	}
	failureStage = "verification"
	parsed, err := protocol.ParseCredentialCreationResponseBody(strings.NewReader(req.Msg.AttestationJson))
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid registration response"))
	}
	credential, err := h.webauthn.CreateCredential(&passkeyUser{id: uid.Bytes[:]}, session.Data, parsed)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("passkey verification failed"))
	}
	if len(credential.ID) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("missing credential ID"))
	}
	data, err := json.Marshal(credential)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	failureStage = "persist"
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	q := h.db.WithTx(tx)
	// Lock the user to make the first-passkey conversion decision atomic.
	var locked pgtype.UUID
	if err := tx.QueryRow(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", uid).Scan(&locked); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	passkeyCount, err := q.CountPasskeysByUser(ctx, uid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	googleCount, err := q.CountGoogleCredentialsByUser(ctx, uid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	becameAccount := passkeyCount == 0 && googleCount == 0
	_, err = q.CreatePasskey(ctx, db.CreatePasskeyParams{CredentialID: credential.ID, UserID: uid, CredentialData: data, Name: passkey.DisplayName(credential.Authenticator.AAGUID)})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("passkey already registered"))
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	props := passkeyEventProperties(ctx, h.db, uid)
	h.analytics.CaptureOnce(uid.String(), "passkey registered", base64.RawURLEncoding.EncodeToString(credential.ID), props)
	if becameAccount {
		props["provider"] = "passkey"
		props["has_account"] = true
		h.analytics.CaptureOnce(uid.String(), "user signed up", uid.String(), props)
	}
	return connect.NewResponse(&userv1.FinishPasskeyRegistrationResponse{CredentialId: base64.RawURLEncoding.EncodeToString(credential.ID), BecameAccount: becameAccount}), nil
}

func (h *PasskeyAccountHandler) ListPasskeys(ctx context.Context, _ *connect.Request[userv1.ListPasskeysRequest]) (*connect.Response[userv1.ListPasskeysResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.db.ListPasskeysByUser(ctx, uid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	result := make([]*userv1.PasskeyInfo, 0, len(rows))
	for _, row := range rows {
		result = append(result, passkeyInfo(row))
	}
	return connect.NewResponse(&userv1.ListPasskeysResponse{Passkeys: result}), nil
}

func (h *PasskeyAccountHandler) ListSignInMethods(ctx context.Context, _ *connect.Request[userv1.ListSignInMethodsRequest]) (*connect.Response[userv1.ListSignInMethodsResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.db.ListPasskeysByUser(ctx, uid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	googleCount, err := h.db.CountGoogleCredentialsByUser(ctx, uid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	result := make([]*userv1.PasskeyInfo, 0, len(rows))
	for _, row := range rows {
		result = append(result, passkeyInfo(row))
	}
	return connect.NewResponse(&userv1.ListSignInMethodsResponse{Passkeys: result, GoogleLinked: googleCount > 0}), nil
}

// UnlinkGoogle removes the Google credential unless it is the account's last
// sign-in method. It takes the same user-row lock as DeletePasskey so the two
// can't race each other into a method-less account.
func (h *PasskeyAccountHandler) UnlinkGoogle(ctx context.Context, _ *connect.Request[userv1.UnlinkGoogleRequest]) (*connect.Response[userv1.UnlinkGoogleResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var locked pgtype.UUID
	if err := tx.QueryRow(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", uid).Scan(&locked); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	q := h.db.WithTx(tx)
	passkeyCount, err := q.CountPasskeysByUser(ctx, uid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if passkeyCount == 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("cannot remove last sign-in method"))
	}
	removed, err := q.DeleteGoogleCredentialsByUser(ctx, uid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if removed == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("google is not linked"))
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	props := passkeyEventProperties(ctx, h.db, uid)
	props["provider"] = "google"
	h.analytics.Capture(uid.String(), "credential unlinked", props)
	return connect.NewResponse(&userv1.UnlinkGoogleResponse{}), nil
}

func (h *PasskeyAccountHandler) RenamePasskey(ctx context.Context, req *connect.Request[userv1.RenamePasskeyRequest]) (*connect.Response[userv1.RenamePasskeyResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := decodePasskeyID(req.Msg.CredentialId)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Msg.Name)
	if len([]rune(name)) < 1 || len([]rune(name)) > 80 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name must be 1 to 80 characters"))
	}
	row, err := h.db.RenamePasskey(ctx, db.RenamePasskeyParams{CredentialID: id, UserID: uid, Name: name})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("passkey not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&userv1.RenamePasskeyResponse{Passkey: passkeyInfo(row)}), nil
}

func (h *PasskeyAccountHandler) DeletePasskey(ctx context.Context, req *connect.Request[userv1.DeletePasskeyRequest]) (*connect.Response[userv1.DeletePasskeyResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := decodePasskeyID(req.Msg.CredentialId)
	if err != nil {
		return nil, err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var locked pgtype.UUID
	if err := tx.QueryRow(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", uid).Scan(&locked); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	q := h.db.WithTx(tx)
	row, err := q.GetPasskeyByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && row.UserID != uid {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("passkey not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	passkeyCount, err := q.CountPasskeysByUser(ctx, uid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	googleCount, err := q.CountGoogleCredentialsByUser(ctx, uid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if passkeyCount <= 1 && googleCount == 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("cannot remove last sign-in method"))
	}
	if _, err := q.DeletePasskey(ctx, db.DeletePasskeyParams{CredentialID: id, UserID: uid}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.CaptureOnce(uid.String(), "passkey removed", req.Msg.CredentialId, passkeyEventProperties(ctx, h.db, uid))
	return connect.NewResponse(&userv1.DeletePasskeyResponse{}), nil
}

func (h *UserHandler) BeginPasskeyLogin(ctx context.Context, _ *connect.Request[userv1.BeginPasskeyLoginRequest]) (*connect.Response[userv1.BeginPasskeyLoginResponse], error) {
	options, session, err := h.webauthn.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	optionsJSON, err := json.Marshal(options.Response)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	sessionJSON, err := json.Marshal(passkeySession{Data: *session})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	token, err := h.challenges.Save(ctx, "login", sessionJSON)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(&userv1.BeginPasskeyLoginResponse{OptionsJson: string(optionsJSON), SessionToken: token}), nil
}

func (h *UserHandler) FinishPasskeyLogin(ctx context.Context, req *connect.Request[userv1.FinishPasskeyLoginRequest]) (*connect.Response[userv1.FinishPasskeyLoginResponse], error) {
	if len(req.Msg.AssertionJson) == 0 || len(req.Msg.AssertionJson) > 64<<10 || !validChallengeToken(req.Msg.SessionToken) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid assertion"))
	}
	raw, err := h.challenges.Take(ctx, "login", req.Msg.SessionToken)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("passkey sign-in failed"))
	}
	var session passkeySession
	if err := json.Unmarshal(raw, &session); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(strings.NewReader(req.Msg.AssertionJson))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("passkey sign-in failed"))
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	q := h.db.WithTx(tx)
	var owner pgtype.UUID
	credential, err := h.webauthn.ValidateDiscoverableLogin(func(rawID, userHandle []byte) (webauthn.User, error) {
		row, err := q.GetPasskeyByIDForUpdate(ctx, rawID)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(row.UserID.Bytes[:], userHandle) {
			return nil, errors.New("credential owner mismatch")
		}
		var saved webauthn.Credential
		if err := json.Unmarshal(row.CredentialData, &saved); err != nil {
			return nil, err
		}
		owner = row.UserID
		return &passkeyUser{id: userHandle, credentials: []webauthn.Credential{saved}}, nil
	}, session.Data, parsed)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("passkey sign-in failed"))
	}
	data, err := json.Marshal(credential)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	rows, err := q.UpdatePasskeyAfterLogin(ctx, db.UpdatePasskeyAfterLoginParams{CredentialID: credential.ID, CredentialData: data})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if rows != 1 {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("passkey sign-in failed"))
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&userv1.FinishPasskeyLoginResponse{UserId: owner.String()}), nil
}

func decodePasskeyID(encoded string) ([]byte, error) {
	id, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(id) == 0 || len(id) > 1024 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid credential ID"))
	}
	return id, nil
}

func validChallengeToken(token string) bool {
	if len(token) != 36 {
		return false
	}
	_, err := uuid.Parse(token)
	return err == nil
}

func passkeyInfo(row *db.PasskeyCredential) *userv1.PasskeyInfo {
	info := &userv1.PasskeyInfo{CredentialId: base64.RawURLEncoding.EncodeToString(row.CredentialID), Name: row.Name, CreatedAt: row.CreatedAt.Time.UTC().Format(time.RFC3339)}
	if row.LastUsedAt.Valid {
		info.LastUsedAt = row.LastUsedAt.Time.UTC().Format(time.RFC3339)
	}
	return info
}

func passkeyEventProperties(ctx context.Context, q *db.Queries, uid pgtype.UUID) map[string]any {
	props := map[string]any{"provider": "passkey", "language": "es", "target_language": "en"}
	if course, err := q.GetActiveCourse(ctx, uid); err == nil {
		props["language"] = course.Language
		props["target_language"] = course.TargetLanguage
	}
	return props
}
