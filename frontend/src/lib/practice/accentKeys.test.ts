import { describe, expect, it } from 'vitest';
import { baseOf, charSet, formsFor, insertAt, replacePrev } from './accentKeys';

describe('baseOf', () => {
	it.each([
		['ß', 's'],
		['œ', 'o'],
		['¿', '?'],
		['¡', '!'],
		['é', 'e'],
		['ñ', 'n'],
		['a', 'a']
	])('%s → %s', (ch, want) => expect(baseOf(ch)).toBe(want));
});

describe('formsFor', () => {
	it.each([
		['es', 'e', ['e', 'é']],
		['es', 'n', ['n', 'ñ']],
		['es', 'u', ['u', 'ú', 'ü']],
		['es', '?', ['?', '¿']],
		['fr', 'e', ['e', 'é', 'è', 'ê', 'ë']],
		['fr', 'é', ['e', 'é', 'è', 'ê', 'ë']],
		['fr', 'è', ['e', 'é', 'è', 'ê', 'ë']],
		['de', 's', ['s', 'ß']],
		['de', 'A', ['A', 'Ä']]
	])('%s %s', (lang, prev, want) => expect(formsFor(prev, lang)).toEqual(want));

	it('is null for letters without accented forms', () => {
		expect(formsFor('b', 'es')).toBeNull();
		expect(formsFor(' ', 'es')).toBeNull();
		expect(formsFor('', 'es')).toBeNull();
		expect(formsFor('e', 'en')).toBeNull();
	});
});

describe('charSet', () => {
	it('is empty for English and unknown languages', () => {
		expect(charSet('en')).toEqual([]);
		expect(charSet('xx')).toEqual([]);
	});
});

describe('edits', () => {
	it('insertAt replaces the selection and moves the caret after', () => {
		expect(insertAt('hola', 1, 3, 'é')).toEqual({ value: 'héa', caret: 2 });
		expect(insertAt('ab', 2, 2, 'ñ')).toEqual({ value: 'abñ', caret: 3 });
	});
	it('replacePrev swaps the previous char and keeps the caret', () => {
		expect(replacePrev('cafe', 4, 'é')).toEqual({ value: 'café', caret: 4 });
		expect(replacePrev('cafe!', 4, 'é')).toEqual({ value: 'café!', caret: 4 });
		expect(replacePrev('x', 0, 'é')).toEqual({ value: 'x', caret: 0 });
	});
});
