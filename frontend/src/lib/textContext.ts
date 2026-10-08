// The analyzed text a page works in, loaded once and shared by every surface
// that shows a piece of it. A surface names the token range it displays
// (TargetText) instead of receiving its own Token[] and savedSenses, so a new
// practice mode gets hover cards, saves and a consistent saved-word state
// without any fetching of its own.
//
// Server side: loadTextContext (lib/server/textProgress.ts). Client side: the
// route calls createTextContext + setTextContext once; TargetText and any
// component that needs raw tokens (dictation) call getTextContext.

import { getContext, setContext } from 'svelte';
import type { Token } from '$lib/gen/text/v1/text_pb';

/** One analyzed text cut to the token window a page works in. */
export type TextContextData = {
	textId: string;
	/** The window's slice of the text; token offsets are relative to it. */
	content: string;
	tokens: Token[];
	savedSenses: Record<string, string>;
};

export type TextSlice = { content: string; tokens: Token[] };

export type TextContext = {
	textId: string;
	/**
	 * The ONE live saved-word map for this text. HoverToken mutates it by
	 * reference, so every surface sharing it reflects a save immediately.
	 */
	savedSenses: Record<string, string>;
	/** Tokens whose position is in [tokenStart, tokenEnd], rebased for buildSegments. Null when none. */
	slice(tokenStart: number, tokenEnd: number): TextSlice | null;
};

/** Cuts [tokenStart, tokenEnd] (inclusive) out of a window, rebasing offsets onto the cut. */
export function sliceTokens(
	content: string,
	tokens: Token[],
	tokenStart: number,
	tokenEnd: number
): TextSlice | null {
	const inRange = tokens.filter((t) => t.position >= tokenStart && t.position <= tokenEnd);
	if (inRange.length === 0) return null;
	const start = inRange[0].start;
	const end = inRange[inRange.length - 1].end;
	return {
		content: content.slice(start, end),
		tokens: inRange.map((t) => ({ ...t, start: t.start - start, end: t.end - start }))
	};
}

/**
 * `savedSenses` must be the caller's reactive ($state) map, not data's plain
 * object: it is the single instance every surface mutates.
 */
export function createTextContext(
	getData: () => Pick<TextContextData, 'textId' | 'content' | 'tokens'>,
	savedSenses: Record<string, string>
): TextContext {
	return {
		get textId() {
			return getData().textId;
		},
		savedSenses,
		slice(tokenStart, tokenEnd) {
			const { content, tokens } = getData();
			return sliceTokens(content, tokens, tokenStart, tokenEnd);
		}
	};
}

/**
 * Brings the live map in line with a fresh server snapshot (a reload after an
 * answer can change statuses) without replacing the object: replacing it would
 * orphan every HoverToken holding the old reference.
 */
export function syncSavedSenses(live: Record<string, string>, fresh: Record<string, string>) {
	for (const key of Object.keys(live)) if (!(key in fresh)) delete live[key];
	for (const [key, status] of Object.entries(fresh)) if (live[key] !== status) live[key] = status;
}

const KEY = Symbol('textContext');

export function setTextContext(context: TextContext) {
	setContext(KEY, context);
}

export function getTextContext(): TextContext | undefined {
	return getContext<TextContext | undefined>(KEY);
}
