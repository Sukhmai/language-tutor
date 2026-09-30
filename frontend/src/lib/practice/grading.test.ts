import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { CheckResult, ReviewMode } from '../gen/vocab/v1/vocab_pb';
import { alignLine, compare, gradeLocally } from './grading';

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

describe('gradeLocally', () => {
	it('defers to the server when the card carries no answer', () => {
		expect(gradeLocally({ mode: ReviewMode.RECALL, answer: '' }, 'hablé')).toBeNull();
	});

	it('grades recognition options case- and whitespace-insensitively', () => {
		const card = { mode: ReviewMode.RECOGNITION, answer: 'to speak' };
		expect(gradeLocally(card, ' To Speak ')).toBe(CheckResult.EXACT);
		expect(gradeLocally(card, 'to eat')).toBe(CheckResult.INCORRECT);
	});

	it('grades recall against the surface form', () => {
		const card = { mode: ReviewMode.RECALL, answer: 'hablé' };
		expect(gradeLocally(card, 'hable')).toBe(CheckResult.CLOSE);
		expect(gradeLocally(card, 'hablo')).toBe(CheckResult.INCORRECT);
	});

	it('defers typed-recognition misses to the server dictionary check', () => {
		const card = { mode: ReviewMode.TYPED_RECOGNITION, answer: 'divertido' };
		expect(gradeLocally(card, 'divertido')).toBe(CheckResult.EXACT);
		expect(gradeLocally(card, 'gracioso')).toBeNull();
		expect(gradeLocally(card, '')).toBe(CheckResult.INCORRECT);
	});

	it('never grades production locally', () => {
		expect(gradeLocally({ mode: ReviewMode.PRODUCTION, answer: 'x' }, 'x')).toBeNull();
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
});
