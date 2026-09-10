// Passage-scoped state for the multi-word selection ribbon: which tokens are
// selected, where the toolbar sits, and which action surface (in-place card,
// Shadow takeover, Ask takeover) is open.
//
// A module-level singleton mirroring studyReport.svelte.ts: TextProgress owns
// the passage and drives selection resolution, while HoverToken (in every token
// span) needs to read it to suppress its hover card and tint the range. There
// is only ever one live selection, so unlike studyReport this needs no
// per-slot registry -- `textId` scopes it to the passage that owns it.
//
// The selection is tracked by `token.position` (already on every span as
// data-token-position, and the unit GetAudioPlayback wants), not array index.
//
// Writes are browser-only: the singleton is shared across concurrent SSR
// requests and its only callers are event handlers / effects that never run on
// the server, so the guards are belt-and-braces.

import { browser } from '$app/environment';
import { m } from '$lib/paraglide/messages.js';
import type { Token } from '$lib/gen/text/v1/text_pb';

export type SelectionAction = 'listen' | 'shadow' | 'translate' | 'ask';

/**
 * The phrase-selection actions, in ribbon order. Single source of truth for
 * both the desktop SelectionRibbon (floating toolbar) and the mobile
 * GlossInspector (sheet slot), so the two can't drift apart. Labels are thunks,
 * not strings, so they re-evaluate when the locale changes.
 */
export const PHRASE_ACTIONS: { id: SelectionAction; label: () => string }[] = [
	{ id: 'listen', label: m.selectionActionListen },
	{ id: 'shadow', label: m.selectionActionShadow },
	{ id: 'translate', label: m.selectionActionTranslate },
	{ id: 'ask', label: m.selectionActionAsk }
];

/**
 * Whether an action's result renders in an inline card, as opposed to a
 * full-screen takeover (`shadow`, `ask`) or nothing. Gates the card in both
 * ribbons.
 */
export function actionHasCard(action: SelectionAction | null): boolean {
	return action === 'listen' || action === 'translate';
}

export type SelectionRect = {
	centreX: number;
	lastLineBottom: number;
	firstLineTop: number;
	height: number;
	columnWidth: number;
};

export type ChatMessage = { role: 'you' | 'tutor'; text: string };

// Trim test from the prototype: a token counts as a word if its surface has
// any letter or combining mark. Punctuation and whitespace tokens do not.
const LETTER = /[\p{L}\p{M}]/u;

class SelectionStore {
	/** The passage that owns the live selection; '' when idle. */
	textId = $state('');
	/** token.position of the drag anchor and current focus; -1 when idle. */
	anchor = $state(-1);
	focus = $state(-1);
	dragging = $state(false);
	/** Resolved, punctuation-trimmed, inclusive token.position range. */
	range = $state<{ lo: number; hi: number } | null>(null);
	rect = $state<SelectionRect | null>(null);
	/** Which action's surface is open; null = just the toolbar. */
	action = $state<SelectionAction | null>(null);
	askOpen = $state(false);
	focusOpen = $state(false);
	thread = $state<ChatMessage[]>([]);
	recording = $state(false);
	/**
	 * Set by resolve() when it produced a range, so the HoverToken under the
	 * mouseup does not treat the drag's end as a save-toggle click. Consumed
	 * once by that guard.
	 */
	suppressNextClick = $state(false);

	/**
	 * Whether a token is inside the selection -- the live (un-trimmed) span
	 * while a drag is in progress, the resolved range once it has ended. Drives
	 * the passage highlight, so it has to update on every mouseover, not just
	 * on release.
	 */
	contains(position: number): boolean {
		if (this.dragging && this.anchor !== -1) {
			const lo = Math.min(this.anchor, this.focus);
			const hi = Math.max(this.anchor, this.focus);
			return position >= lo && position <= hi;
		}
		return this.range !== null && position >= this.range.lo && position <= this.range.hi;
	}

	/**
	 * Start a drag. `position` is null when the pointer went down on inter-word
	 * whitespace or line-leading rather than a word: the drag is still armed and
	 * the first token the pointer crosses becomes the anchor, so a selection can
	 * begin from the gaps the way native text selection does.
	 */
	begin(textId: string, position: number | null): void {
		if (!browser) return;
		this.#reset();
		this.textId = textId;
		this.anchor = position ?? -1;
		this.focus = position ?? -1;
		this.dragging = true;
	}

	extend(position: number): void {
		if (!browser || !this.dragging) return;
		if (this.anchor === -1) this.anchor = position;
		this.focus = position;
	}

	/** Pointer left the passage mid-drag: stop tracking, resolve nothing. */
	cancelDrag(): void {
		if (this.dragging) this.dragging = false;
	}

	/**
	 * End a drag. `tokens` is the passage's full token list (each carrying
	 * `.position`); `measure` maps a resolved [lo, hi] position range to its
	 * on-screen rect. A same-position anchor/focus was a click, not a drag --
	 * it falls through to today's save-toggle path with no range set.
	 */
	resolve(tokens: Token[], measure: (lo: number, hi: number) => SelectionRect | null): void {
		if (!browser || !this.dragging) return;
		this.dragging = false;

		// anchor === -1: the pointer went down off a word and never crossed one.
		// anchor === focus: a plain click -- HoverToken runs today's save toggle.
		if (this.anchor === -1 || this.anchor === this.focus) {
			this.#reset();
			return;
		}

		let lo = Math.min(this.anchor, this.focus);
		let hi = Math.max(this.anchor, this.focus);
		const surfaceAt = (pos: number) => tokens.find((t) => t.position === pos)?.surface ?? '';
		while (lo < hi && !LETTER.test(surfaceAt(lo))) lo++;
		while (hi > lo && !LETTER.test(surfaceAt(hi))) hi--;

		if (lo === hi && !LETTER.test(surfaceAt(lo))) {
			// The drag spanned only punctuation / whitespace between two words.
			this.#reset();
			return;
		}

		this.range = { lo, hi };
		this.rect = measure(lo, hi);
		this.suppressNextClick = true;
	}

	pick(action: SelectionAction): void {
		if (action === 'shadow') {
			this.openFocus();
			return;
		}
		if (action === 'ask') {
			this.openAsk();
			return;
		}
		// Toggling the same glance closes its card; picking another swaps it.
		this.action = this.action === action ? null : action;
	}

	openAsk(): void {
		this.action = 'ask';
		this.askOpen = true;
		this.thread = [];
	}

	/** Back to text: the thread is deliberately discarded (handoff decision). */
	closeAsk(): void {
		this.askOpen = false;
		this.action = null;
		this.thread = [];
	}

	openFocus(): void {
		this.action = 'shadow';
		this.focusOpen = true;
	}

	closeFocus(): void {
		this.focusOpen = false;
		this.action = null;
		this.recording = false;
	}

	pushMessage(role: 'you' | 'tutor', text: string): void {
		this.thread = [...this.thread, { role, text }];
	}

	/**
	 * Replace the last tutor turn's text, or append a new tutor turn if the
	 * last message is the learner's. Used to accumulate a streamed reply
	 * without pushing a bubble per delta.
	 */
	setLastTutor(text: string): void {
		const last = this.thread.at(-1);
		if (last?.role === 'tutor') {
			this.thread = [...this.thread.slice(0, -1), { role: 'tutor', text }];
		} else {
			this.thread = [...this.thread, { role: 'tutor', text }];
		}
	}

	clear(): void {
		if (!browser) return;
		this.#reset();
	}

	#reset(): void {
		this.textId = '';
		this.anchor = -1;
		this.focus = -1;
		this.dragging = false;
		this.range = null;
		this.rect = null;
		this.action = null;
		this.askOpen = false;
		this.focusOpen = false;
		this.thread = [];
		this.recording = false;
		this.suppressNextClick = false;
	}
}

export const selection = new SelectionStore();

/** Tokens whose position falls inside `range` (inclusive). */
export function selectedTokens(tokens: Token[], range: { lo: number; hi: number } | null): Token[] {
	if (!range) return [];
	return tokens.filter((t) => t.position >= range.lo && t.position <= range.hi);
}

/**
 * The selected phrase as it reads in the source, inter-word spacing included.
 * Sliced from `content` by the outer tokens' offsets rather than joining
 * surfaces (which would drop the gaps buildSegments preserves).
 */
export function selectedText(
	content: string,
	tokens: Token[],
	range: { lo: number; hi: number } | null
): string {
	const sel = selectedTokens(tokens, range);
	if (sel.length === 0) return '';
	return content.slice(sel[0].start, sel[sel.length - 1].end).trim();
}
