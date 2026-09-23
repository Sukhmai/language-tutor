// Shared "start the next set" action -- the sidebar's dashed slot, the hub's
// passage-row play button, NextSetCard, and the recap chain's empty arc all
// begin a set the same way. One instance per caller (each has its own
// in-flight guard); not a singleton like mobile.svelte.ts, since a slot on
// the hub and one in the recap sidebar can be mounted at the same time.

import { goto } from '$app/navigation';
import { rememberReturnTo } from '$lib/returnTo';

export class BeginNextSet {
	#inFlight = $state(false);

	get inFlight(): boolean {
		return this.#inFlight;
	}

	begin = (): void => {
		if (this.#inFlight) return;
		this.#inFlight = true;
		rememberReturnTo('/practice');
		void goto('/practice/session');
	};
}
