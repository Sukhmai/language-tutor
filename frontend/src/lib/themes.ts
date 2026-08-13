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
};

export type ThemeName = 'horizon' | 'codex';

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
		colorfulErrorExtra: '#d55170'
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
		colorfulErrorExtra: '#5c2415'
	}
};

export const defaultThemeName: ThemeName = 'horizon';
