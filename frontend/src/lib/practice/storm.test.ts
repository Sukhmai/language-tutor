import { describe, expect, it } from 'vitest';
import {
	acceptedAnswers,
	comboBonus,
	comboProgress,
	displayGloss,
	formatClock,
	gradeAnswer,
	normalizeAnswer,
	senseMeaning
} from './storm';

describe('comboBonus', () => {
	it('pays at each threshold only', () => {
		expect([4, 5, 6, 12, 20, 30].map(comboBonus)).toEqual([0, 3, 0, 5, 7, 10]);
	});
	it('repeats +10 every further 10 past 30', () => {
		expect([35, 40, 50, 41].map(comboBonus)).toEqual([0, 10, 10, 0]);
	});
});

describe('comboProgress', () => {
	it('tracks progress toward the next threshold', () => {
		expect(comboProgress(0)).toBe(0);
		expect(comboProgress(4)).toBeCloseTo(0.8);
		expect(comboProgress(5)).toBe(0);
		expect(comboProgress(8)).toBeCloseTo(3 / 7);
		expect(comboProgress(35)).toBeCloseTo(0.5);
	});
});

describe('normalizeAnswer', () => {
	it('lowercases, strips accents and punctuation, collapses spaces', () => {
		expect(normalizeAnswer('  Café,  Brûlée! ')).toBe('cafe brulee');
	});
});

describe('grading', () => {
	const tener = ['to have; to possess (transitive, literally)', 'to have to [with que (+ infinitive)]'];
	it('accepts any listed gloss, with or without a leading article/to', () => {
		expect(gradeAnswer('have', tener)).toBe(true);
		expect(gradeAnswer('To Possess', tener)).toBe(true);
		expect(gradeAnswer('have to', tener)).toBe(true);
		expect(gradeAnswer('hold', tener)).toBe(false);
		expect(gradeAnswer('', tener)).toBe(false);
	});
	it('splits on slashes and commas and drops nested notes', () => {
		expect(acceptedAnswers(['of / from'])).toEqual(new Set(['of', 'from']));
		expect(gradeAnswer('grace', ['grace, charm'])).toBe(true);
		expect(gradeAnswer('scared', ['scared'])).toBe(true);
	});
	it('keeps a bare article when that is the whole gloss', () => {
		expect(gradeAnswer('the', ['the'])).toBe(true);
		expect(gradeAnswer('a', ['a, an'])).toBe(true);
	});
	it('answers with the definition after a pointer lead', () => {
		const chica = ['female equivalent of chico: girl'];
		expect(gradeAnswer('girl', chica)).toBe(true);
		expect(displayGloss(chica)).toBe('girl');
		const apagon = ['ellipsis of bajón de electricidad (“power outage”)'];
		expect(gradeAnswer('power outage', apagon)).toBe(true);
		expect(displayGloss(apagon)).toBe('power outage');
		// A quoted example inside a real definition is left alone.
		expect(senseMeaning('to say “hello” (informal)')).toBe('to say “hello” (informal)');
	});
	it('strips a leading article from the attempt', () => {
		expect(gradeAnswer('the coffee', ['coffee'])).toBe(true);
	});
});

describe('displayGloss', () => {
	it('shows the best sense without notes', () => {
		expect(displayGloss(['to have; to possess; to be (a condition) (transitive)', 'to hold'])).toBe(
			'to have, to possess'
		);
		expect(displayGloss([])).toBe('');
	});
});

describe('formatClock', () => {
	it('formats m:ss and clamps at zero', () => {
		expect(formatClock(180)).toBe('3:00');
		expect(formatClock(9.2)).toBe('0:10');
		expect(formatClock(-3)).toBe('0:00');
	});
});

describe("displayGloss short glosses", () => {
  it("shows only the short glosses of the primary sense", () => {
    expect(displayGloss(["to be able to, can", "gift"])).toBe("can");
  });
  it("falls back to the first glosses when none are short", () => {
    expect(displayGloss(["a title of respect to a man, prefixed to first names"])).toBe(
      "a title of respect to a man, prefixed to first names",
    );
  });
});
