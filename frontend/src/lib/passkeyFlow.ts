// Browser side of the passkey ceremonies. The SvelteKit routes under
// /auth/passkey/login and /api/passkey/register relay to Go, which owns the
// challenge and verification; this module only drives the browser prompt.

import {
	WebAuthnAbortService,
	browserSupportsWebAuthn,
	platformAuthenticatorIsAvailable,
	startAuthentication,
	startRegistration
} from '@simplewebauthn/browser';

/** How a failed ceremony should be presented. */
export type PasskeyFailure =
	/** We cancelled it ourselves (closed the chooser); show nothing. */
	| 'aborted'
	/** The user dismissed the browser/OS prompt, or no credential was offered. */
	| 'dismissed'
	| 'failed';

export class PasskeyRequestError extends Error {
	constructor(readonly status: number) {
		super(`passkey request failed (${status})`);
	}
}

export function classifyPasskeyError(error: unknown): PasskeyFailure {
	const e = error as { name?: string; code?: string } | null;
	if (e?.code === 'ERROR_CEREMONY_ABORTED') return 'aborted';
	if (e?.name === 'NotAllowedError' || e?.name === 'AbortError') return 'dismissed';
	return 'failed';
}

/** True when this browser can create a passkey on a built-in authenticator. */
export async function passkeysSupported(): Promise<boolean> {
	try {
		return browserSupportsWebAuthn() && (await platformAuthenticatorIsAvailable());
	} catch {
		return false;
	}
}

/** Cancels any prompt that is still open (chooser closed, page left). */
export function cancelPasskeyCeremony(): void {
	WebAuthnAbortService.cancelCeremony();
}

async function post(url: string, body?: unknown): Promise<Record<string, unknown>> {
	const res = await fetch(url, {
		method: 'POST',
		headers: { 'content-type': 'application/json' },
		body: JSON.stringify(body ?? {})
	});
	if (!res.ok) throw new PasskeyRequestError(res.status);
	return res.json();
}

/** Creates a passkey for the current (guest or signed-in) user. */
export async function createPasskey(): Promise<{ becameAccount: boolean }> {
	const begin = (await post('/api/passkey/register/options')) as {
		options: Parameters<typeof startRegistration>[0]['optionsJSON'];
		sessionToken: string;
	};
	const attestation = await startRegistration({ optionsJSON: begin.options });
	const done = (await post('/api/passkey/register/verify', {
		sessionToken: begin.sessionToken,
		attestation
	})) as { becameAccount: boolean };
	return { becameAccount: done.becameAccount };
}

/** Signs in with a discoverable passkey (no username). */
export async function signInWithPasskey(): Promise<void> {
	const begin = (await post('/auth/passkey/login/options')) as {
		options: Parameters<typeof startAuthentication>[0]['optionsJSON'];
		sessionToken: string;
	};
	const assertion = await startAuthentication({ optionsJSON: begin.options });
	await post('/auth/passkey/login/verify', { sessionToken: begin.sessionToken, assertion });
}
