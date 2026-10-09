import { describe, expect, it } from 'vitest';
import type { Token } from '$lib/gen/text/v1/text_pb';
import { sliceTokens, syncSavedSenses } from './textContext';

// "Hola, mundo bonito" -> Hola(0) ,(1) mundo(2) bonito(3)
const content = 'Hola, mundo bonito';
const tok = (position: number, start: number, end: number) =>
	({ position, start, end, surface: content.slice(start, end) }) as Token;
const tokens = [tok(0, 0, 4), tok(1, 4, 5), tok(2, 6, 11), tok(3, 12, 18)];

describe('sliceTokens', () => {
	it('rebases offsets onto the cut and keeps positions', () => {
		const slice = sliceTokens(content, tokens, 2, 3);
		expect(slice?.content).toBe('mundo bonito');
		expect(slice?.tokens.map((t) => [t.position, t.start, t.end])).toEqual([
			[2, 0, 5],
			[3, 6, 12]
		]);
	});

	it('is inclusive on both ends', () => {
		expect(sliceTokens(content, tokens, 0, 0)?.content).toBe('Hola');
	});

	it('is null when no token falls in range', () => {
		expect(sliceTokens(content, tokens, 9, 12)).toBeNull();
	});
});

describe('syncSavedSenses', () => {
	it('updates in place, dropping removed keys', () => {
		const live: Record<string, string> = { a: 'new', b: 'learning' };
		const same = live;
		syncSavedSenses(live, { b: 'strong', c: 'new' });
		expect(live).toBe(same);
		expect(live).toEqual({ b: 'strong', c: 'new' });
	});
});
