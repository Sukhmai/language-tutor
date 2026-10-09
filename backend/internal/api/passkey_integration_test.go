package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"

	"connectrpc.com/connect"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/redis/go-redis/v9"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	userv1 "github.com/sukhmai/language-tutor/internal/gen/user/v1"
	"github.com/sukhmai/language-tutor/internal/passkey"
)

func TestPasskeyRegistrationRequiresDiscoverableCredentialAndBoundUser(t *testing.T) {
	url := os.Getenv("PASSKEY_TEST_REDIS_URL")
	if url == "" {
		t.Skip("set PASSKEY_TEST_REDIS_URL for Redis integration test")
	}
	pool := welcomeTestPool(t)
	q := db.New(pool)
	user, err := q.CreateUser(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	other, err := q.CreateUser(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	options, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(options)
	defer client.Close()
	wn, err := webauthn.New(&webauthn.Config{RPDisplayName: "Amari", RPID: "localhost", RPOrigins: []string{"http://localhost:5173"}})
	if err != nil {
		t.Fatal(err)
	}
	h := &PasskeyAccountHandler{pool: pool, db: q, webauthn: wn, challenges: passkey.NewChallenges(client)}
	ctx := auth.WithUserID(context.Background(), user.ID.String())
	begin, err := h.BeginPasskeyRegistration(ctx, connect.NewRequest(&userv1.BeginPasskeyRegistrationRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		AuthenticatorSelection struct {
			ResidentKey      string `json:"residentKey"`
			UserVerification string `json:"userVerification"`
		} `json:"authenticatorSelection"`
	}
	if err := json.Unmarshal([]byte(begin.Msg.OptionsJson), &body); err != nil {
		t.Fatal(err)
	}
	if body.AuthenticatorSelection.ResidentKey != "required" || body.AuthenticatorSelection.UserVerification != "required" {
		t.Fatalf("registration options: %+v", body.AuthenticatorSelection)
	}
	login, err := (&UserHandler{webauthn: wn, challenges: passkey.NewChallenges(client)}).BeginPasskeyLogin(context.Background(), connect.NewRequest(&userv1.BeginPasskeyLoginRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	var loginBody struct {
		UserVerification string `json:"userVerification"`
	}
	if err := json.Unmarshal([]byte(login.Msg.OptionsJson), &loginBody); err != nil {
		t.Fatal(err)
	}
	if loginBody.UserVerification != "required" {
		t.Fatalf("login user verification: %q", loginBody.UserVerification)
	}
	otherCtx := auth.WithUserID(context.Background(), other.ID.String())
	_, err = h.FinishPasskeyRegistration(otherCtx, connect.NewRequest(&userv1.FinishPasskeyRegistrationRequest{SessionToken: begin.Msg.SessionToken, AttestationJson: `{}`}))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("cross-user finish: %v", err)
	}
}

func TestPasskeyManagementPreservesSignInMethod(t *testing.T) {
	pool := welcomeTestPool(t)
	q := db.New(pool)
	user, err := q.CreateUser(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithUserID(context.Background(), user.ID.String())
	h := &PasskeyAccountHandler{pool: pool, db: q}
	id1, id2 := []byte("credential-one"), []byte("credential-two")
	for _, id := range [][]byte{id1, id2} {
		if _, err := q.CreatePasskey(ctx, db.CreatePasskeyParams{CredentialID: id, UserID: user.ID, CredentialData: []byte(`{}`), Name: "Passkey"}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := h.ListPasskeys(ctx, connect.NewRequest(&userv1.ListPasskeysRequest{}))
	if err != nil || len(list.Msg.Passkeys) != 2 {
		t.Fatalf("list: %v, %v", list, err)
	}
	first := base64.RawURLEncoding.EncodeToString(id1)
	second := base64.RawURLEncoding.EncodeToString(id2)
	if _, err := h.RenamePasskey(ctx, connect.NewRequest(&userv1.RenamePasskeyRequest{CredentialId: first, Name: " Laptop "})); err != nil {
		t.Fatal(err)
	}
	row, err := q.GetPasskeyByID(ctx, id1)
	if err != nil || row.Name != "Laptop" {
		t.Fatalf("rename: %v, %v", row, err)
	}
	if _, err := h.DeletePasskey(ctx, connect.NewRequest(&userv1.DeletePasskeyRequest{CredentialId: first})); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DeletePasskey(ctx, connect.NewRequest(&userv1.DeletePasskeyRequest{CredentialId: second})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("last passkey deletion: %v", err)
	}
	if _, err := q.CreateCredential(ctx, db.CreateCredentialParams{UserID: user.ID, Type: db.CredentialTypeGoogle, CredentialData: []byte(`{"sub":"passkey-management-test"}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DeletePasskey(ctx, connect.NewRequest(&userv1.DeletePasskeyRequest{CredentialId: second})); err != nil {
		t.Fatal(err)
	}
	count, err := q.CountPasskeysByUser(ctx, user.ID)
	if err != nil || count != 0 {
		t.Fatalf("remaining passkeys: %d, %v", count, err)
	}
}

func TestUnlinkGoogleKeepsALastSignInMethod(t *testing.T) {
	pool := welcomeTestPool(t)
	q := db.New(pool)
	user, err := q.CreateUser(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithUserID(context.Background(), user.ID.String())
	h := &PasskeyAccountHandler{pool: pool, db: q}
	if _, err := q.CreateCredential(ctx, db.CreateCredentialParams{UserID: user.ID, Type: db.CredentialTypeGoogle, CredentialData: []byte(`{"sub":"unlink-test"}`)}); err != nil {
		t.Fatal(err)
	}
	methods, err := h.ListSignInMethods(ctx, connect.NewRequest(&userv1.ListSignInMethodsRequest{}))
	if err != nil || !methods.Msg.GoogleLinked || len(methods.Msg.Passkeys) != 0 {
		t.Fatalf("methods: %v, %v", methods, err)
	}
	if _, err := h.UnlinkGoogle(ctx, connect.NewRequest(&userv1.UnlinkGoogleRequest{})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("unlink only method: %v", err)
	}
	if _, err := q.CreatePasskey(ctx, db.CreatePasskeyParams{CredentialID: []byte("unlink-passkey"), UserID: user.ID, CredentialData: []byte(`{}`), Name: "Passkey"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.UnlinkGoogle(ctx, connect.NewRequest(&userv1.UnlinkGoogleRequest{})); err != nil {
		t.Fatal(err)
	}
	if _, err := h.UnlinkGoogle(ctx, connect.NewRequest(&userv1.UnlinkGoogleRequest{})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("unlink twice: %v", err)
	}
}

func TestPasskeyManagementCannotReachAnotherUser(t *testing.T) {
	pool := welcomeTestPool(t)
	q := db.New(pool)
	owner, err := q.CreateUser(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	other, err := q.CreateUser(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	id := []byte("owned-credential")
	if _, err := q.CreatePasskey(context.Background(), db.CreatePasskeyParams{CredentialID: id, UserID: owner.ID, CredentialData: []byte(`{}`), Name: "Passkey"}); err != nil {
		t.Fatal(err)
	}
	h := &PasskeyAccountHandler{pool: pool, db: q}
	ctx := auth.WithUserID(context.Background(), other.ID.String())
	encoded := base64.RawURLEncoding.EncodeToString(id)
	if _, err := h.RenamePasskey(ctx, connect.NewRequest(&userv1.RenamePasskeyRequest{CredentialId: encoded, Name: "stolen"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-user rename: %v", err)
	}
	if _, err := h.DeletePasskey(ctx, connect.NewRequest(&userv1.DeletePasskeyRequest{CredentialId: encoded})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-user delete: %v", err)
	}
}

func TestDecodePasskeyID(t *testing.T) {
	for _, value := range []string{"", "not-base64!"} {
		if _, err := decodePasskeyID(value); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("%q: %v", value, err)
		}
	}
	if decoded, err := decodePasskeyID(base64.RawURLEncoding.EncodeToString([]byte("passkey"))); err != nil || string(decoded) != "passkey" {
		t.Fatalf("valid ID: %q, %v", decoded, err)
	}
}
