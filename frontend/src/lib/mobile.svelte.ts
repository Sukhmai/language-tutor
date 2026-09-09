// Client-seeded viewport flag for the mobile reader treatment.
//
// The rest of the app is deliberately CSS-only for breakpoints so server and
// client render byte-identically. The mobile reader needs real JS (sheet
// detents, scroll-driven retract, tap-to-inspect), so this flag gates the
// JS-only mobile subtrees. Shared navigation chrome is CSS-responsive.
//
// It starts `false`, so SSR and the first hydration pass match. `start()` is
// called once from the root layout's onMount; only then does the flag flip,
// in a listener, so `{#if mobile.active}` subtrees mount client-only and never
// cause a hydration mismatch. CSS transforms the desktop rail into a drawer at
// <=700px, so there is no flash of a desktop layout before the listener runs.
//
// Gated on width, not `pointer: coarse` / `hover: none`: width is the design's
// contract ("fluid from 320pt") and keeps narrow-window desktop testing honest.

import { browser } from '$app/environment';

const QUERY = '(max-width: 700px)';

class MobileState {
	#active = $state(false);
	#started = false;

	get active(): boolean {
		return this.#active;
	}

	/** Wire up the media query. Idempotent; safe to call from onMount. */
	start(): void {
		if (!browser || this.#started) return;
		this.#started = true;
		const mql = window.matchMedia(QUERY);
		this.#active = mql.matches;
		mql.addEventListener('change', (event) => {
			this.#active = event.matches;
		});
	}
}

export const mobile = new MobileState();
