// Presentation-only state for the mobile reader experience. No data-layer concern
// lives here -- the study data is still the studyReport singleton and the
// phrase selection is still the selection singleton. This is the mobile
// equivalent of HoverToken's per-instance `active` boolean, hoisted so the
// bottom sheet can read which token to inspect, plus the sheet/video chrome
// flags. Drawer state belongs to the shared ThreeColumnLayout.
//
// A module-level singleton, mirroring studyReport / selection. Writes are
// browser-only for the same belt-and-braces reason: the singleton is shared
// across concurrent SSR requests, and its only callers are event handlers.

import { browser } from '$app/environment';
import type { Token } from '$lib/gen/text/v1/text_pb';

export type SheetDetent = 'retracted' | 'peek' | 'half' | 'full';

/**
 * Everything a single-word inspector needs to render and persist without
 * depending on a route-specific registry. Keep the live saved-sense map by
 * reference so the inspector and every rendered occurrence update together.
 */
export type InspectedToken = {
	textId: string;
	position: number;
	token: Token;
	savedSenses: Record<string, string>;
	/** Set on screens that stage words for a later save instead of saving on
	    tap (practice's listen-first); the inspector's bookmark then stages. */
	stage?: StageControl;
};

/** A screen-owned staging set, keyed by vocabularyKey(). isStaged must read
    reactive state so every token and the inspector follow a toggle. */
export type StageControl = {
	isStaged: (key: string) => boolean;
	toggle: (token: Token) => void;
};

// Order matters: index is used for "one detent up / down" stepping.
export const DETENT_ORDER: SheetDetent[] = ['retracted', 'peek', 'half', 'full'];

class ReaderUiState {
	/** Which token the sheet inspector is showing; null = no single-word gloss. */
	#inspectedToken = $state.raw<InspectedToken | null>(null);
	#sheetDetent = $state<SheetDetent>('peek');
	/** Live visible height of the sheet above the safe-area inset, in px. */
	#sheetHeightPx = $state(0);
	/** `{LANG}` for the top-bar eyebrow, written by the reader page. */
	#eyebrowLang = $state('');
	/** The video's language is still the submitted guess; show a pending label. */
	#eyebrowPending = $state(false);
	/** The passage has finished analysis and has tokens -- gates the top-bar
	    `?` that summons the gesture key. Written by TextProgress. */
	#keyAvailable = $state(false);
	/** The gesture key should show its `▶ seek` row (reader has a video). */
	#keyHasVideo = $state(false);
	/** Whether the mobile gesture-key popover is showing. */
	#actionKeyOpen = $state(false);

	get inspectedToken(): InspectedToken | null {
		return this.#inspectedToken;
	}
	get sheetDetent(): SheetDetent {
		return this.#sheetDetent;
	}
	get sheetHeightPx(): number {
		return this.#sheetHeightPx;
	}
	get eyebrowPending(): boolean {
		return this.#eyebrowPending;
	}
	get eyebrowLang(): string {
		return this.#eyebrowLang;
	}
	get keyAvailable(): boolean {
		return this.#keyAvailable;
	}
	get keyHasVideo(): boolean {
		return this.#keyHasVideo;
	}
	get actionKeyOpen(): boolean {
		return this.#actionKeyOpen;
	}

	/** The video shrinks to a transport strip once the sheet passes peek. */
	get videoCollapsed(): boolean {
		return this.#sheetDetent === 'half' || this.#sheetDetent === 'full';
	}

	/** Open the single-word inspector and lift the sheet to at least `half`. */
	inspect(token: InspectedToken): void {
		if (!browser) return;
		this.#inspectedToken = token;
		if (this.#sheetDetent === 'retracted' || this.#sheetDetent === 'peek') {
			this.#sheetDetent = 'half';
		}
	}

	clearInspect(): void {
		if (!browser) return;
		this.#inspectedToken = null;
	}

	setDetent(detent: SheetDetent): void {
		if (!browser) return;
		this.#sheetDetent = detent;
	}

	setSheetHeight(px: number): void {
		if (!browser) return;
		this.#sheetHeightPx = px;
	}

	setEyebrowLang(lang: string, pending = false): void {
		if (!browser) return;
		this.#eyebrowLang = lang;
		this.#eyebrowPending = pending;
	}

	/** TextProgress reports whether the gesture key has anything to describe
	    yet, and whether to include the video-seek row. Clearing availability
	    also dismisses an open popover so it can't outlive its passage. */
	setKeyContext(available: boolean, hasVideo: boolean): void {
		if (!browser) return;
		this.#keyAvailable = available;
		this.#keyHasVideo = hasVideo;
		if (!available) this.#actionKeyOpen = false;
	}

	setActionKeyOpen(open: boolean): void {
		if (!browser) return;
		this.#actionKeyOpen = open;
	}

	toggleActionKey(): void {
		if (!browser) return;
		this.#actionKeyOpen = !this.#actionKeyOpen;
	}

	/** Route change / teardown: drop transient reader chrome.

	    Note: `keyAvailable` / `keyHasVideo` are deliberately NOT cleared here.
	    They track whether an analyzed TextProgress is mounted, and TextProgress
	    owns that lifecycle -- it sets them from a mount effect and clears them
	    in onDestroy. This reset runs from `afterNavigate`, which SvelteKit fires
	    *after* the incoming page's child effects, so clearing them here would
	    clobber the just-mounted reader's setKeyContext(true) and leave the
	    mobile top-bar `?` permanently hidden (the effect never re-runs). */
	reset(): void {
		if (!browser) return;
		this.#inspectedToken = null;
		this.#sheetDetent = 'peek';
		this.#actionKeyOpen = false;
	}
}

export const readerUi = new ReaderUiState();
