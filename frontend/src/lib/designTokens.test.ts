// Guards the token layer. Scans every <style> block in src/**/*.svelte and
// fails on raw values for the categories that have tokens.
import { describe, expect, it } from 'vitest';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const SRC = fileURLToPath(new URL('..', import.meta.url));
const ALLOWED_BREAKPOINTS = new Set([700, 1023]);
// SVG fills for the brand marks are intentionally fixed ink.
const COLOR_ALLOWLIST = new Set(['lib/BrandMark.svelte', 'lib/CourseMark.svelte']);

function svelteFiles(dir: string): string[] {
	return readdirSync(dir).flatMap((name) => {
		const p = join(dir, name);
		if (statSync(p).isDirectory()) return name === 'paraglide' || name === 'gen' ? [] : svelteFiles(p);
		return p.endsWith('.svelte') ? [p] : [];
	});
}

const RAW_COLOR = /#[0-9a-f]{3,8}\b|rgba?\(|hsla?\(/i;
const DECL = /(?:^|[;{\s])([a-z-]+)\s*:\s*([^;{}]+?)\s*(?=[;}])/g;

type Rule = (prop: string, value: string) => string | null;

const rules: Rule[] = [
	(prop, v) => (RAW_COLOR.test(v) && !prop.startsWith('--') ? 'raw color — use a theme var' : null),
	(prop, v) =>
		prop === 'font-size' && !/^(var\(--text-[a-z-]+\)|inherit|[\d.]+em)$/.test(v)
			? 'font-size — use var(--text-*)'
			: null,
	(prop, v) => (prop === 'font' && /\d(px|rem)\b/.test(v) ? 'font shorthand with literal size' : null),
	(prop, v) =>
		prop === 'letter-spacing' && !/^(var\(--tracking-[a-z]+\)|0|inherit|normal)$/.test(v)
			? 'letter-spacing — use var(--tracking-*)'
			: null,
	(prop, v) =>
		/^border(-(top|bottom)-(left|right))?-radius$/.test(prop) &&
		!v.split(/\s+/).every((t) => /^(var\(--radius-[a-z]+\)|50%|0|inherit)$/.test(t))
			? 'border-radius — use var(--radius-*)'
			: null,
	(prop, v) =>
		// Elevation must use a token. Not elevation, so allowed: rings (0 0 0 …),
		// inset indicator bars/rings, 1px underline shims (0 1px 0 …) and glows
		// (var(--glow), 0 0 <blur> …).
		prop === 'box-shadow' &&
		!/^(none|var\(--elev-[a-z]+\)|var\(--glow\)|0 0 0 .*|0 0 [\d.]+(px|rem) .*|0 1px 0 .*|inset .*)$/.test(v)
			? 'box-shadow — use var(--elev-*)'
			: null,
	(prop, v) =>
		prop === 'outline' && v !== 'none' && v !== '0' && v !== 'var(--focus-ring)'
			? 'outline — use var(--focus-ring)'
			: null
];

describe('design tokens', () => {
	it('svelte styles only use tokens for type, radius, elevation, focus and color', () => {
		const violations: string[] = [];
		for (const file of svelteFiles(SRC)) {
			const rel = relative(SRC, file).replaceAll('\\', '/');
			const src = readFileSync(file, 'utf8');
			for (const [, css] of src.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)) {
				for (const m of css.matchAll(/@media[^{]*\((?:max|min)-width:\s*(\d+)px\)/g)) {
					if (!ALLOWED_BREAKPOINTS.has(Number(m[1]))) violations.push(`${rel}: @media ${m[1]}px — use 700 or 1023`);
				}
				for (const [, prop, value] of css.matchAll(DECL)) {
					for (const rule of rules) {
						const msg = rule(prop, value.trim());
						if (msg && !(msg.startsWith('raw color') && COLOR_ALLOWLIST.has(rel))) {
							violations.push(`${rel}: ${prop}: ${value.trim()} — ${msg}`);
						}
					}
				}
			}
		}
		expect(violations).toEqual([]);
	});
});
