import { describe, expect, it } from 'vitest';
import { learnerSlice } from './learnerTokens';

describe('learnerSlice', () => {
	const stored = [
		{ surface: 'Hola', lemma: 'hola', pos: 'INTJ', start: 0, end: 4, translation: 'hello' },
		{ surface: 'mundo', lemma: 'mundo', pos: 'NOUN', start: 5, end: 10 }
	];

	it('turns stored tokens into positioned, read-only tokens', () => {
		const slice = learnerSlice('Hola mundo', stored);
		expect(slice?.content).toBe('Hola mundo');
		expect(slice?.tokens.map((t) => [t.position, t.surface, t.translation, t.lexemeId])).toEqual([
			[0, 'Hola', 'hello', ''],
			[1, 'mundo', '', '']
		]);
	});

	it('is null without tokens or with offsets outside the sentence', () => {
		expect(learnerSlice('Hola mundo', undefined)).toBeNull();
		expect(learnerSlice('Hola mundo', [])).toBeNull();
		expect(learnerSlice('Hola', stored)).toBeNull();
		expect(learnerSlice('', stored)).toBeNull();
	});
});
