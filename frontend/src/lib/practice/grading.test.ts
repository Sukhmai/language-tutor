import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { CheckResult } from '../gen/vocab/v1/vocab_pb';
import { alignLine, compare, gradeLocally, isAccentSlip, lineAccepted, matchesGloss } from './grading';

// Shared with the Go implementation's TestCompare.
const cases = JSON.parse(
	readFileSync(
		new URL('../../../../backend/internal/review/testdata/compare_cases.json', import.meta.url),
		'utf8'
	)
) as { name: string; typed: string; correct: string; want: 'exact' | 'close' | 'incorrect' }[];

const results = {
	exact: CheckResult.EXACT,
	close: CheckResult.CLOSE,
	incorrect: CheckResult.INCORRECT
};

describe('compare', () => {
	it.each(cases)('$name', ({ typed, correct, want }) => {
		expect(compare(typed, correct)).toBe(results[want]);
	});
});

// Shared with the Go implementation's TestCompareLine.
const lineCases = JSON.parse(
	readFileSync(
		new URL('../../../../backend/internal/review/testdata/line_cases.json', import.meta.url),
		'utf8'
	)
) as { name: string; typed: string; correct: string; errors: number }[];

describe('alignLine', () => {
	for (const tc of lineCases) {
		it(tc.name, () => {
			expect(alignLine(tc.typed, tc.correct).errors).toBe(tc.errors);
		});
	}

	it('marks each side word by word', () => {
		const result = alignLine(
			'el primer gran secreto la porciones',
			'El primer secreto: las porciones.'
		);
		const marks = (side: typeof result.correct) =>
			side.segments.filter((s) => s.word !== null).map((s) => `${s.text}:${side.ok[s.word!]}`);
		expect(marks(result.correct)).toEqual([
			'El:true',
			'primer:true',
			'secreto:true',
			'las:false',
			'porciones:true'
		]);
		expect(marks(result.typed)).toEqual([
			'el:true',
			'primer:true',
			'gran:false',
			'secreto:true',
			'la:false',
			'porciones:true'
		]);
		expect(result.correct.segments.map((s) => s.text).join('')).toBe(
			'El primer secreto: las porciones.'
		);
	});

	it('labels accent slips and typos as near, case as a hit', () => {
		const result = alignLine('el pais primero secreto las', 'El país primer secreto: las');
		expect(result.words.map((w) => w.status)).toEqual(['hit', 'near', 'near', 'hit', 'hit']);
		expect(result.words[1].typed).toBe('pais');
	});

	it('pairs a different word as wrong and an unheard one as miss', () => {
		const wrong = alignLine('la casa verde', 'la mesa verde');
		expect(wrong.words.map((w) => w.status)).toEqual(['hit', 'wrong', 'hit']);
		expect(wrong.words[1].typed).toBe('casa');
		const miss = alignLine('la verde', 'la mesa grande verde');
		expect(miss.words.map((w) => w.status)).toEqual(['hit', 'miss', 'miss', 'hit']);
	});

	it('collects mid-line extras but not edge extras', () => {
		expect(alignLine('el hola pais es', 'el país es').extras).toEqual(['hola']);
		expect(alignLine('bueno la mesa', 'la mesa').extras).toEqual([]);
	});
});

describe('isAccentSlip', () => {
	it('flags a dropped accent but not a typo or a case-only difference', () => {
		expect(isAccentSlip('cafe', 'café')).toBe(true);
		expect(isAccentSlip('Cafe', 'café')).toBe(true);
		expect(isAccentSlip('Café', 'café')).toBe(false);
		expect(isAccentSlip('cfaé', 'café')).toBe(false);
		expect(isAccentSlip('cafe', 'cafe')).toBe(false);
	});
});

describe('matchesGloss', () => {
	it('accepts any ;-separated item, with or without "to"', () => {
		expect(matchesGloss('usually', 'normally; usually; most of the time')).toBe(true);
		expect(matchesGloss('compare', 'to compare')).toBe(true);
		expect(matchesGloss('we compare', 'to compare')).toBe(true);
	});
	it('ignores qualifiers, case and edge punctuation', () => {
		expect(matchesGloss('Bank.', 'bank (financial institution)')).toBe(true);
	});
	it('accepts plurals and rejects other words', () => {
		expect(matchesGloss('companies', 'company')).toBe(true);
		expect(matchesGloss('table', 'chair')).toBe(false);
		expect(matchesGloss('', 'chair')).toBe(false);
	});
	it('requires every listed sense to be accepted', () => {
		expect(matchesGloss('big, table', 'big; large')).toBe(false);
		expect(matchesGloss('big, large', 'big; large')).toBe(true);
	});
});

describe('lineAccepted', () => {
	it('is exact below four words, then one slip per four', () => {
		expect(lineAccepted('hola mundo', 'hola mundo')).toBe(true);
		expect(lineAccepted('hola gato', 'hola mundo')).toBe(false);
		expect(lineAccepted('uno dos tres cuatro', 'uno dos tres cuatro')).toBe(true);
		expect(lineAccepted('uno dos tres gato', 'uno dos tres cuatro')).toBe(true);
		expect(lineAccepted('uno dos gato perro', 'uno dos tres cuatro')).toBe(false);
		expect(lineAccepted('uno gato tres perro cinco seis siete ocho', 'uno dos tres cuatro cinco seis siete ocho')).toBe(true);
		expect(lineAccepted('uno gato perro loro cinco seis siete ocho', 'uno dos tres cuatro cinco seis siete ocho')).toBe(false);
	});
});

describe('gradeLocally', () => {
	it('grades choice kinds by option index', () => {
		expect(gradeLocally('recognition', '2', { correct: '2' })).toBe(true);
		expect(gradeLocally('comprehension', '1', { correct: '2' })).toBe(false);
	});
	it('accepts a meaning alternative', () => {
		expect(gradeLocally('meaning', 'house', { translation: 'home', alternatives: 'house|dwelling' })).toBe(true);
	});
	it('accepts cloze slips but not other words', () => {
		expect(gradeLocally('cloze', 'esta', { text: 'está' })).toBe(true);
		expect(gradeLocally('cloze', 'estoy', { text: 'está' })).toBe(false);
	});
	it('defers when ungradable or the answer is missing', () => {
		expect(gradeLocally('shadow', '', { text: 'x' })).toBeNull();
		expect(gradeLocally('cloze', 'x', null)).toBeNull();
	});
});
