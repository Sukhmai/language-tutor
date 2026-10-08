# Passkey backend contract

The Go API owns WebAuthn verification and credential storage. The browser must
call SvelteKit routes, never the Go services directly. SvelteKit owns the Redis
login session and must enforce same-origin POST requests and rate-limit the
public login endpoints by client IP/guest identity.

## Enrollment and account settings

`user.v1.PasskeyAccountService` requires the same BFF-minted JWT as other
authenticated Go services. This applies to guests, who already have a
`users.id` and session. Call `BeginPasskeyRegistration`, pass its `options_json`
to `@simplewebauthn/browser.startRegistration`, then send the browser result as
`attestation_json` with `session_token` to `FinishPasskeyRegistration`.

The finish response returns a base64url `credential_id` and `became_account`.
When `became_account` is true, SvelteKit must replace/refresh its Redis session
with `hasAccount=true` for the same user ID; no guest data moves. Use
`ListPasskeys`, `RenamePasskey`, and `DeletePasskey` for settings. IDs in those
RPCs are the base64url strings returned by registration/list. Deletion returns
`FailedPrecondition` for the last passkey of an account without Google.

## Sign-in

The public `user.v1.UserService.BeginPasskeyLogin` returns `options_json` and a
single-use `session_token`. Pass the options to
`@simplewebauthn/browser.startAuthentication`; send its result as
`assertion_json` to `FinishPasskeyLogin`. The response `user_id` is verified by
Go. Only after it arrives should SvelteKit create a new session for that user,
set `hasAccount=true`, replace the cookie, and destroy the prior guest session.
As with Google sign-in, temporary guest data on a different browser is not
merged into the returning account. A failed finish requires a fresh begin.

The BFF should capture `user signed in` only after its session write succeeds,
and capture sign-in failures under the current guest/user UUID without logging
WebAuthn payloads. Browser prompt exposure is browser analytics. Go captures
credential commits with `passkey registered` / `passkey removed` and the first
credential with `user signed up`.

No email recovery or recovery codes exist. The UI should encourage a second
passkey and explain that losing every passkey can lock out a passkey-only
account.

## Sign-in methods and unlinking

`PasskeyAccountService.ListSignInMethods` returns the passkeys plus
`google_linked`. `UnlinkGoogle` removes the Google credential and returns
`FailedPrecondition` when no passkey remains (it takes the same user-row lock as
`DeletePasskey`, so two removals can't race an account to zero methods) and
`NotFound` if Google isn't linked. Re-linking Google is the normal OAuth flow
while signed in.

Registration stores `Passkey · <Provider>` as the credential `name` when the
AAGUID is in `internal/passkey/aaguid.go` (a curated subset of the community
AAGUID list), else `Passkey`. Users can still rename via `RenamePasskey`.

## Frontend routes (BFF)

| Route | Purpose |
|---|---|
| `POST /auth/passkey/login/options`, `/verify` | public sign-in; verify replaces the session and destroys the old one |
| `POST /api/passkey/register/options`, `/verify` | enrollment; first credential flips the session to `hasAccount` |
| `GET /api/passkey/methods` | settings list |
| `PATCH`/`DELETE /api/passkey/[id]`, `DELETE /api/passkey/google` | rename / remove |

All mutating routes enforce a same-origin `Origin` header; the public login
routes are rate limited per client IP (Redis, fail-open).
