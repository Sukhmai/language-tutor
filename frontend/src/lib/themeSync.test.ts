// themes.ts, app.css and app.html each name the themes; keep them in lockstep.
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { defaultThemeName, themeNames } from './themes';

const read = (p: string) => readFileSync(fileURLToPath(new URL(p, import.meta.url)), 'utf8');

describe('theme registry', () => {
	it('every theme has an app.css block with the same variable set', () => {
		const css = read('../app.css');
		const blocks = new Map<string, string[]>();
		for (const m of css.matchAll(/\[data-theme='([a-z]+)'\]\s*\{([^}]*)\}/g)) {
			blocks.set(m[1], [...m[2].matchAll(/(--[a-z-]+)\s*:/g)].map((v) => v[1]).sort());
		}
		expect([...blocks.keys()].sort()).toEqual([...themeNames].sort());
		const reference = blocks.get(defaultThemeName);
		for (const [name, vars] of blocks) expect(vars, name).toEqual(reference);
	});

	it("app.html's pre-paint list matches the non-default themes", () => {
		const html = read('../app.html');
		const list = html.match(/var overrides = \[([^\]]*)\]/)?.[1] ?? '';
		const names = [...list.matchAll(/'([a-z]+)'/g)].map((m) => m[1]).sort();
		expect(names).toEqual(themeNames.filter((n) => n !== defaultThemeName).sort());
	});
});
