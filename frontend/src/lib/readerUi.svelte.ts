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

export type SheetDetent = 'retracted' | 'peek' | 'half' | 'full';

export type InspectedToken = { textId: string; position: number };

// Order matters: index is used for "one detent up / down" stepping and for the
// pool-non-empty clamp (never below `peek`).
export const DETENT_ORDER: SheetDetent[] = ['retracted', 'peek', 'half', 'full'];

class ReaderUiState {
	/** Which token the sheet inspector is showing; null = no single-word gloss. */
	#inspectedToken = $state<InspectedToken | null>(null);
	#sheetDetent = $state<SheetDetent>('peek');
	/** Live visible height of the sheet above the safe-area inset, in px. */
	#sheetHeightPx = $state(0);
	/** `{LANG}` for the top-bar eyebrow, written by the reader page. */
	#eyebrowLang = $state('');

	get inspectedToken(): InspectedToken | null {
		return this.#inspectedToken;
	}
	get sheetDetent(): SheetDetent {
		return this.#sheetDetent;
	}
	get sheetHeightPx(): number {
		return this.#sheetHeightPx;
	}
	get eyebrowLang(): string {
		return this.#eyebrowLang;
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

	setEyebrowLang(lang: string): void {
		if (!browser) return;
		this.#eyebrowLang = lang;
	}

	/** Route change / teardown: drop transient reader chrome. */
	reset(): void {
		if (!browser) return;
		this.#inspectedToken = null;
		this.#sheetDetent = 'peek';
	}
}

export const readerUi = new ReaderUiState();
