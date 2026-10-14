// Whether any bottom sheet is currently occupying the strip above the mobile
// nav. SheetShell registers while its sheet is open (modal) or extended past
// the retracted detent; floating UI that lives in that same strip (the
// account nudge) reads `occupied` and steps aside instead of covering it.
//
// Counter rather than boolean so two sheets overlapping during a handoff
// don't clear each other. Writes are browser-only: the singleton is shared
// across concurrent SSR requests, and callers are effects, which don't run
// on the server anyway. The increment reads before it writes, so it runs
// untracked: acquire() is called from an $effect, which would otherwise
// subscribe to the very count it is bumping and loop (effect_update_depth_exceeded).

import { untrack } from 'svelte';
import { browser } from '$app/environment';

class SheetPresence {
	#count = $state(0);

	get occupied(): boolean {
		return this.#count > 0;
	}

	/** Mark a sheet as present; returns the matching release function. */
	acquire(): () => void {
		if (!browser) return () => {};
		untrack(() => {
			this.#count += 1;
		});
		return () => {
			untrack(() => {
				this.#count = Math.max(0, this.#count - 1);
			});
		};
	}
}

export const sheetPresence = new SheetPresence();
