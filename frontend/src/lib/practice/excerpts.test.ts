import { describe, expect, it } from 'vitest';
import { buildExcerptEntries, type ExcerptRange, type ExcerptSet } from './excerpts';

const range = (tokenStart: number, tokenEnd: number): ExcerptRange => ({
	tokenStart,
	tokenEnd,
	startMillis: tokenStart * 100,
	endMillis: tokenEnd * 100,
	hasAudio: true,
	text: `t${tokenStart}`
});
const set = (setId: string, status: string, tokenStart: number, tokenEnd: number): ExcerptSet => ({
	setId,
	status,
	tokenStart,
	tokenEnd,
	startMillis: 0,
	endMillis: 0,
	hasAudio: true,
	excerpt: `set ${setId}`,
	correctCount: 5,
	gradedCount: 6,
	items: [{ section: 'warmup', outcome: 'correct' }]
});

describe('buildExcerptEntries', () => {
	it('marks the first undone excerpt next and the rest later', () => {
		const entries = buildExcerptEntries([range(40, 60), range(0, 20), range(80, 99)], []);
		expect(entries.map((e) => [e.tokenStart, e.number, e.state])).toEqual([
			[0, 1, 'next'],
			[40, 2, 'later'],
			[80, 3, 'later']
		]);
	});

	it('keeps a done range that is no longer suggested and drops overlapping suggestions', () => {
		const entries = buildExcerptEntries(
			[range(0, 20), range(18, 35), range(50, 70)],
			[set('new', 'completed', 10, 30), set('old', 'completed', 12, 30)]
		);
		expect(entries.map((e) => [e.tokenStart, e.state, e.done?.setId])).toEqual([
			[10, 'done', 'new'],
			[50, 'next', undefined]
		]);
		expect(entries[0].text).toBe('set new');
		expect(entries[0].done?.items[0]).toEqual({ section: 'warmup', completed: true, outcome: 'correct' });
	});

	it('resumes an active set on the same range and ignores abandoned ones', () => {
		const entries = buildExcerptEntries(
			[range(0, 20), range(40, 60)],
			[set('a', 'active', 40, 60), set('b', 'abandoned', 0, 20)]
		);
		expect(entries.map((e) => [e.state, e.activeSetId])).toEqual([
			['next', undefined],
			['later', 'a']
		]);
	});
});
