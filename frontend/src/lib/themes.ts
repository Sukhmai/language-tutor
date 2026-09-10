// Theme palette definitions, modeled after monkeytype's theme system
// (https://github.com/monkeytypegame/monkeytype/blob/d7eb4b76f3b3000199022ea52a52365b9346b8d0/frontend/src/ts/constants/themes.ts).
// Each theme is a flat set of hex colors; the active theme is applied as
// CSS custom properties on :root by the theme store.

export type Theme = {
	bg: string;
	main: string;
	caret: string;
	sub: string;
	subAlt: string;
	text: string;
	error: string;
	errorExtra: string;
	colorfulError: string;
	colorfulErrorExtra: string;
	labelPos: string;
	labelTense: string;
	labelMood: string;
	labelPerson: string;
	labelNumber: string;
};

export type ThemeName = 'horizon' | 'codex' | 'eink' | 'slate' | 'ember' | 'linen' | 'mist';

// The five grammatical-label hues come in two sets: pastel tones for dark
// backgrounds, and deeper versions of the same hues for near-white pages,
// where the pastels lose legibility at 100% color-mix (see eink).
const darkLabels = {
	labelPos: '#7fb2c9',
	labelTense: '#c9a227',
	labelMood: '#a97fc9',
	labelPerson: '#c97f9e',
	labelNumber: '#7fc98f'
} as const;

const lightLabels = {
	labelPos: '#2f5f75',
	labelTense: '#8a6d1e',
	labelMood: '#5f3f75',
	labelPerson: '#7a3f52',
	labelNumber: '#3f6b47'
} as const;

export const themes: Record<ThemeName, Theme> = {
	horizon: {
		bg: '#1c1e26',
		caret: '#bbbbbb',
		main: '#c4a88a',
		sub: '#db886f',
		subAlt: '#17181f',
		text: '#bbbbbb',
		error: '#d55170',
		errorExtra: '#ff3d3d',
		colorfulError: '#d55170',
		colorfulErrorExtra: '#d55170',
		...darkLabels
	},
	// The original hand-picked palette (dark ink + rubric-red + gold leaf),
	// kept as a selectable theme now that eink is the default.
	codex: {
		bg: '#1c2333',
		caret: '#c9a227',
		main: '#c1502e',
		sub: '#8d8672',
		subAlt: '#262f45',
		text: '#ede3d0',
		error: '#8a3620',
		errorExtra: '#5c2415',
		colorfulError: '#8a3620',
		colorfulErrorExtra: '#5c2415',
		...darkLabels
	},
	// Paper-and-ink palette modeled on e-reader displays: near-white bg,
	// near-black text, and everything else desaturated grays — no color
	// used for anything but the error states, which carry a saturated
	// brick-red so "wrong" still registers against the warm paper.
	eink: {
		bg: '#eeebe1',
		caret: '#000000',
		main: '#3a3a38',
		sub: '#8a8578',
		subAlt: '#e0dccd',
		text: '#1c1c1a',
		error: '#9e2b2b',
		errorExtra: '#6e1f1f',
		colorfulError: '#9e2b2b',
		colorfulErrorExtra: '#6e1f1f',
		...lightLabels
	},
	// Blue-gray dusk: cool near-black ground, cold reading text, and a pale
	// steel accent. The high-contrast dark option next to horizon's warmth.
	slate: {
		bg: '#0f141a',
		caret: '#dfe7ef',
		main: '#8fb8d8',
		sub: '#6e7d8b',
		subAlt: '#161d26',
		text: '#dbe4ec',
		error: '#d4707f',
		errorExtra: '#ff8f9c',
		colorfulError: '#d4707f',
		colorfulErrorExtra: '#ff8f9c',
		...darkLabels
	},
	// Lamplight on a brown desk: warmer and dimmer than codex, with a copper
	// accent carrying the active state instead of rubric red.
	ember: {
		bg: '#17130f',
		caret: '#f0e6d8',
		main: '#e08a4e',
		sub: '#8d7f72',
		subAlt: '#201a15',
		text: '#ece2d5',
		error: '#cc6a52',
		errorExtra: '#f0906f',
		colorfulError: '#cc6a52',
		colorfulErrorExtra: '#f0906f',
		...darkLabels
	},
	// Uncoated paper with terracotta ink. Warmer than eink and more committed:
	// one earthen accent carries every active state on a near-white page.
	linen: {
		bg: '#f5f2ec',
		caret: '#262320',
		main: '#8a4b34',
		sub: '#8c8578',
		subAlt: '#eae4d8',
		text: '#22201c',
		error: '#97403a',
		errorExtra: '#6f2a26',
		colorfulError: '#97403a',
		colorfulErrorExtra: '#6f2a26',
		...lightLabels
	},
	// Overcast morning: a cool grey page for bright rooms, with an indigo
	// accent. The light counterpart to slate.
	mist: {
		bg: '#eef1f4',
		caret: '#1b2229',
		main: '#34589c',
		sub: '#7e8894',
		subAlt: '#e1e6ec',
		text: '#1b2229',
		error: '#96434c',
		errorExtra: '#6d2b32',
		colorfulError: '#96434c',
		colorfulErrorExtra: '#6d2b32',
		...lightLabels
	}
};

export const defaultThemeName: ThemeName = 'eink';
