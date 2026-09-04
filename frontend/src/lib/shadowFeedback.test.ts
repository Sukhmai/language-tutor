import { describe, it, expect } from 'vitest';
import {
	worstPhonemes,
	weakPhonemes,
	missedWords,
	takeaway,
	type WordScore,
	type FeedbackResult
} from './shadowFeedback';

const word = (over: Partial<WordScore> = {}): WordScore => ({
	surface: 'x',
	accuracyScore: 90,
	errorType: 'none',
	phonemes: [],
	...over
});

const result = (over: Partial<FeedbackResult> = {}): FeedbackResult => ({
	pronScore: 88,
	accuracyScore: 88,
	completenessScore: 100,
	words: [],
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

describe('takeaway priority order', () => {
	it('1: skipped words when completeness is low and there are omissions', () => {
		const t = takeaway(
			result({
				completenessScore: 70,
				words: [word({ surface: 'casa', errorType: 'omission' }), word({ surface: 'roja', errorType: 'omission' })]
			}),
			null
		);
		expect(t.key).toBe('shadowTakeawaySkipped');
		expect(t.params.words).toEqual(['casa', 'roja']);
	});

	it('2: a badly-off recurring phoneme beats pace/pitch', () => {
		const bad = { phonemes: [{ phoneme: 'rr', accuracyScore: 20 }] };
		const t = takeaway(
			result({ words: [word(bad), word(bad)] }),
			{ paceRatio: 2, rhythmScore: 10, intonationScore: 10 }
		);
		expect(t.key).toBe('shadowTakeawayPhoneme');
		expect(t.params.sound).toBe('rr');
		expect(t.params.count).toBe(2);
	});

	it('3: pace when nothing worse, direction from the ratio', () => {
		const t = takeaway(result({ words: [word()] }), { paceRatio: 0.6, rhythmScore: 50, intonationScore: 80 });
		expect(t.key).toBe('shadowTakeawayPace');
		expect(t.params.dir).toBe('faster');
	});

	it('4: flat pitch when scored but low', () => {
		const t = takeaway(result({ words: [word()] }), { paceRatio: 1.05, rhythmScore: 80, intonationScore: 30 });
		expect(t.key).toBe('shadowTakeawayPitch');
	});

	it('5: retry the weakest word under 60', () => {
		const t = takeaway(result({ words: [word({ surface: 'perro', accuracyScore: 45 })] }), null);
		expect(t.key).toBe('shadowTakeawayRetry');
		expect(t.params.word).toBe('perro');
		expect(t.params.score).toBe(45);
	});

	it('6: solid fallback carries the overall score', () => {
		const t = takeaway(result({ pronScore: 92, words: [word({ accuracyScore: 90 })] }), {
			paceRatio: 1,
			rhythmScore: 90,
			intonationScore: 85
		});
		expect(t.key).toBe('shadowTakeawaySolid');
		expect(t.params.score).toBe(92);
	});
});
