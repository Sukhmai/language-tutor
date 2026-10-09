import { describe, expect, it } from 'vitest';
import { activeWord, alignTimings, summarize } from './dictationLogic';

describe('summarize', () => {
	it('counts each status and picks the pill from the verdict', () => {
		const words = [
			{ status: 'hit' as const },
			{ status: 'near' as const, typed: 'pais' },
			{ status: 'wrong' as const, typed: 'x' },
			{ status: 'miss' as const }
		];
		expect(summarize(words, ['y'], false)).toEqual({
			heard: 2, total: 4, accent: 1, missed: 1, wrong: 1, extra: 1, pill: 'missed'
		});
		expect(summarize(words.slice(0, 2), [], true).pill).toBe('accents');
		expect(summarize(words.slice(0, 1), [], true).pill).toBe('correct');
	});
});

describe('alignTimings', () => {
	const timings = [
		{ surface: 'antes,', startMillis: 0, endMillis: 300 },
		{ surface: 'El', startMillis: 300, endMillis: 500 },
		{ surface: 'país', startMillis: 500, endMillis: 900 },
		{ surface: 'es', startMillis: 900, endMillis: 1000 }
	];
	it('skips bleed words and ignores accents and punctuation', () => {
		const spans = alignTimings(['el', 'pais', 'es', 'grande'], timings);
		expect(spans).toEqual([
			{ start: 0.3, end: 0.5 },
			{ start: 0.5, end: 0.9 },
			{ start: 0.9, end: 1 },
			null
		]);
		expect(activeWord(spans, 0.6)).toBe(1);
		expect(activeWord(spans, 5)).toBe(-1);
	});
});
