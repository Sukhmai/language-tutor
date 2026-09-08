// Whether the reader's Action Key card starts open.
//
// The card is a first-run legend for the four reader gestures. It opens by
// default on a user's first analyzed text and collapses to a bare "?" once
// dismissed; the choice is remembered so it stays collapsed across reloads and
// navigation between texts.
//
// Plain functions rather than a store class (cf. theme.svelte.ts): this pref
// has a single consumer and no reactive fan-out. "No stored value" is treated
// as "first visit", so the card shows once and then only on request.

import { browser } from '$app/environment';

const KEY = 'actionKey.open';

export function readActionKeyOpen(): boolean {
	if (!browser) return true;
	try {
		const stored = localStorage.getItem(KEY);
		return stored === null ? true : stored === 'true';
	} catch {
		// Private-mode / disabled storage: behave like a first visit.
		return true;
	}
}

export function writeActionKeyOpen(open: boolean): void {
	if (!browser) return;
	try {
		localStorage.setItem(KEY, open ? 'true' : 'false');
	} catch {
		// Nothing to do -- the card just won't remember the choice.
	}
}
