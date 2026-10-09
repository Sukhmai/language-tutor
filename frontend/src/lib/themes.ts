// Theme registry. Colors live ONLY in app.css ([data-theme='…'] blocks).
// Swatches render <span data-theme={name}> and read var(--main-color), so
// nothing here repeats a hex value. app.html's blocking script keeps its own
// copy of the non-default names; themeSync.test.ts asserts all three agree.

export const themeNames = ['eink', 'linen', 'mist', 'codex', 'horizon', 'slate', 'ember'] as const;
export type ThemeName = (typeof themeNames)[number];

export const defaultThemeName: ThemeName = 'eink';

export function isThemeName(value: string): value is ThemeName {
	return (themeNames as readonly string[]).includes(value);
}
