// Pure rules for the settings "Sign-in methods" list.

export interface PasskeyMethod {
	id: string;
	name: string;
	createdAt: string;
	lastUsedAt: string | null;
}

export interface SignInMethodsState {
	googleLinked: boolean;
	passkeys: PasskeyMethod[];
}

export function methodCount({ googleLinked, passkeys }: SignInMethodsState): number {
	return passkeys.length + (googleLinked ? 1 : 0);
}

/** The last remaining method can't be removed (no recovery path exists). */
export function canRemove(state: SignInMethodsState): boolean {
	return methodCount(state) > 1;
}

/** A lone passkey with no Google fallback: nudge the user to add a second. */
export function needsSecondPasskey(state: SignInMethodsState): boolean {
	return !state.googleLinked && state.passkeys.length === 1;
}
