// Registry of the texts currently on screen, so the study panel in
// +layout.svelte can report on data that lives inside TextProgress.
//
// Why a registry rather than props: on `/` there is one TextProgress, but on
// /chat/[id] and /submit ChatPanel renders one per assistant reply, buried
// where the layout cannot reach it. Registering makes `/` the N=1 case of
// the same code path. A server endpoint was the other option and was
// rejected -- it cannot reflect HoverToken's optimistic save/unsave without
// a round trip, and the chips shrinking the instant you save a word is the
// point of the panel.
//
// THREE INVARIANTS. Each of these looks like cruft and silently breaks
// something when "cleaned up":
//
//  1. #slots is $state.raw. It must hand back the *exact* savedSenses proxy
//     TextProgress created, because HoverToken mutates that object by
//     reference and TextReport's $derived subscribes by reading its keys.
//     Copying or spreading savedSenses anywhere in here kills live coverage
//     updates. $state.raw also avoids deep-proxying `tokens`, which in a long
//     chat thread is thousands of proto messages re-proxied on every publish.
//
//  2. #raw is a plain, non-reactive mirror. publish() and release() are
//     called from an $effect; if they read the reactive field they also
//     write, that effect would depend on its own output and re-run forever.
//     So writes are computed from #raw and only assigned to #slots.
//
//  3. Writes are browser-only. A module-level singleton is shared across
//     concurrent SSR requests, which would leak one user's tokens into
//     another's render. The only caller is an $effect (which never runs on
//     the server), so this is belt-and-braces -- but it is what makes the
//     singleton safe to reason about.
//
// The add pool lives here too, for one reason: it has three readers in three
// different subtrees -- TextReport builds it, StudyPoolCommit (in the panel
// footer, outside TextReport) commits it, and HoverToken marks pooled words
// in the passage. Prop-threading across all three is not possible; both of
// the others already import this singleton. It is client-only staging state
// and never reaches the server until commit.

import { browser } from '$app/environment';
import { type StudySlot } from './textReport';

type SlotData = Omit<StudySlot, 'slotId' | 'seq'>;

class StudyReportStore {
	// See invariant 2. Source of truth; never read reactively.
	#raw: Record<string, StudySlot> = {};
	// See invariant 1. The reactive view, replaced wholesale on every change.
	#slots = $state.raw<Record<string, StudySlot>>({});
	#nextSeq = 0;
	// Vocabulary keys staged for bulk add, in pool order. Raw for the same
	// reason as #slots: it is replaced wholesale, never mutated in place.
	#poolKeys = $state.raw<string[]>([]);
	// The key under an active drag, so the passage can ring that word while
	// it is being moved. Null whenever no drag is in flight.
	#draggingKey = $state.raw<string | null>(null);
	// Bumped by the footer after a successful commit. TextReport watches it and
	// reloads the next preset-sized batch -- it owns the chip list, so it is
	// the only place that can choose one.
	#refillToken = $state.raw(0);

	/** Registered texts in registration order. */
	get slots(): StudySlot[] {
		return Object.values(this.#slots).sort((a, b) => a.seq - b.seq);
	}

	/**
	 * Register or update a slot. Keyed by slot id rather than text id so two
	 * mounts of the same text (two replies with identical content) cannot
	 * clobber each other's registration or release; deduping by text id is
	 * the aggregation's job, not the registry's.
	 */
	publish(slotId: string, data: SlotData): void {
		if (!browser) return;
		const seq = this.#raw[slotId]?.seq ?? this.#nextSeq++;
		this.#raw = { ...this.#raw, [slotId]: { slotId, seq, ...data } };
		this.#slots = this.#raw;
	}

	release(slotId: string): void {
		if (!(slotId in this.#raw)) return;
		const next = { ...this.#raw };
		delete next[slotId];
		this.#raw = next;
		this.#slots = next;
	}

	/**
	 * Mirror a save/unsave into every registered text's live map, so the same
	 * exact sense updates in every chat reply it appears in, not just the one that
	 * was clicked. A no-op when nothing is registered, which is what keeps
	 * /practice (HoverToken with its own local map, no TextProgress) working.
	 */
	applySenseStatus(senseID: string, status: string | undefined): void {
		if (!browser) return;
		for (const slot of Object.values(this.#raw)) {
			if (status === undefined) delete slot.savedSenses[senseID];
			else slot.savedSenses[senseID] = status;
		}
	}

	/** Vocabulary keys staged for bulk add, in the order the reader built. */
	get poolKeys(): string[] {
		return this.#poolKeys;
	}

	/** The key under an active drag, or null. */
	get draggingKey(): string | null {
		return this.#draggingKey;
	}

	isPooled(key: string): boolean {
		return this.#poolKeys.includes(key);
	}

	/** Replace the pool wholesale -- what a preset tap and the derived prune do. */
	setPool(keys: string[]): void {
		if (!browser) return;
		this.#poolKeys = keys;
	}

	addToPool(key: string): void {
		if (!browser || this.#poolKeys.includes(key)) return;
		this.#poolKeys = [...this.#poolKeys, key];
	}

	removeFromPool(key: string): void {
		if (!browser || !this.#poolKeys.includes(key)) return;
		this.#poolKeys = this.#poolKeys.filter((pooled) => pooled !== key);
	}

	clearPool(): void {
		if (!browser) return;
		this.#poolKeys = [];
	}

	setDragging(key: string | null): void {
		if (!browser) return;
		this.#draggingKey = key;
	}

	get refillToken(): number {
		return this.#refillToken;
	}

	/** Ask whoever owns preset selection to restock the emptied pool. */
	requestRefill(): void {
		if (!browser) return;
		this.#refillToken += 1;
	}
}

export const studyReport = new StudyReportStore();
