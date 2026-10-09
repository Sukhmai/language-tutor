import { describe, it, expect } from 'vitest';
import {
	worstPhonemes,
	weakPhonemes,
	missedWords,
	type WordScore
} from './shadowFeedback';

const word = (over: Partial<WordScore> = {}): WordScore => ({
	surface: 'x',
	accuracyScore: 90,
	errorType: 'none',
	phonemes: [],
	...over
});

describe('worstPhonemes', () => {
	it('keeps only recurring low sounds, worst first, capped at 3', () => {
		const words = [
			word({ phonemes: [{ phoneme: 'r', accuracyScore: 20 }, { phoneme: 's', accuracyScore: 95 }] }),
			word({ phonemes: [{ phoneme: 'r', accuracyScore: 40 }, { phoneme: 'l', accuracyScore: 30 }] }),
			word({ phonemes: [{ phoneme: 'b', accuracyScore: 10 }] }) // count 1 -> dropped
		];
		const got = worstPhonemes(words);
		expect(got.map((b) => b.phoneme)).toEqual(['r']);
		expect(got[0].avg).toBe(30);
		expect(got[0].count).toBe(2);
	});

	it('ignores phonemes inside insertion words', () => {
		const words = [
			word({ errorType: 'insertion', phonemes: [{ phoneme: 'z', accuracyScore: 5 }] }),
			word({ errorType: 'insertion', phonemes: [{ phoneme: 'z', accuracyScore: 5 }] })
		];
		expect(worstPhonemes(words)).toEqual([]);
	});
});

describe('missedWords', () => {
	it('flags low accuracy or any error type, never insertions', () => {
		const words = [
			word({ surface: 'ok', accuracyScore: 95 }),
			word({ surface: 'low', accuracyScore: 55 }),
			word({ surface: 'omit', accuracyScore: 100, errorType: 'omission' }),
			word({ surface: 'ins', accuracyScore: 10, errorType: 'insertion' })
		];
		expect(missedWords(words).map((w) => w.surface)).toEqual(['low', 'omit']);
	});
});

describe('weakPhonemes', () => {
	it('keeps every low-average sound for the diagnostic panel, including one-offs', () => {
		const sounds = weakPhonemes([
			word({ phonemes: [{ phoneme: 'rr', accuracyScore: 42 }] }),
			word({ phonemes: [{ phoneme: 's', accuracyScore: 68 }] }),
			word({ phonemes: [{ phoneme: 'a', accuracyScore: 91 }] }),
			word({ errorType: 'insertion', phonemes: [{ phoneme: 'x', accuracyScore: 10 }] })
		]);
		expect(sounds.map((sound) => sound.phoneme)).toEqual(['rr', 's']);
	});
});
