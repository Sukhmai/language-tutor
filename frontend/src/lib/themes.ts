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

export type ThemeName = 'horizon' | 'codex' | 'eink';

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
		labelPos: '#7fb2c9',
		labelTense: '#c9a227',
		labelMood: '#a97fc9',
		labelPerson: '#c97f9e',
		labelNumber: '#7fc98f'
	},
	// The original hand-picked palette (dark ink + rubric-red + gold leaf),
	// kept as a selectable theme now that horizon is the default.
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
		labelPos: '#7fb2c9',
		labelTense: '#c9a227',
		labelMood: '#a97fc9',
		labelPerson: '#c97f9e',
		labelNumber: '#7fc98f'
	},
	// Paper-and-ink palette modeled on e-reader displays: near-white bg,
	// near-black text, and everything else desaturated grays — no color
	// used for anything but the (still muted) error states.
	eink: {
		bg: '#eeebe1',
		caret: '#000000',
		main: '#3a3a38',
		sub: '#8a8578',
		subAlt: '#e0dccd',
		text: '#1c1c1a',
		error: '#6b4646',
		errorExtra: '#4a2e2e',
		colorfulError: '#6b4646',
		colorfulErrorExtra: '#4a2e2e',
		// Darker, deeper versions of the same five hues used elsewhere, so
		// chip text stays legible at 100% color-mix against a near-white
		// page instead of the pastel tones meant for a dark bg.
		labelPos: '#2f5f75',
		labelTense: '#8a6d1e',
		labelMood: '#5f3f75',
		labelPerson: '#7a3f52',
		labelNumber: '#3f6b47'
	}
};

export const defaultThemeName: ThemeName = 'horizon';
