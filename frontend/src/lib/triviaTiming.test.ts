import { describe, expect, it } from 'vitest';
import { advanceTriviaClock, buzz, initialTriviaClock, revealedClues, sentenceIndex } from './triviaTiming';

const clues = ['uno dos tres', 'cuatro cinco', 'seis siete', 'ocho nueve'];

describe('continuous trivia reader', () => {
	it('reveals words at the selected WPM across sentence boundaries', () => {
		let clock = initialTriviaClock(clues);
		[clock] = advanceTriviaClock(clock, 1_000, 120);
		expect(clock.revealedWords).toBe(2);
		[clock] = advanceTriviaClock(clock, 500, 240);
		expect(clock.revealedWords).toBe(4);
		expect(sentenceIndex(clock)).toBe(2);
		expect(revealedClues(clues, clock.revealedWords)).toEqual(['uno dos tres', 'cuatro']);
	});

	it('freezes on buzz and times out after ten visible seconds', () => {
		let clock = buzz(initialTriviaClock(clues));
		[clock] = advanceTriviaClock(clock, 8_000, 180, false);
		expect(clock.answerMs).toBe(10_000);
		let event;
		[clock, event] = advanceTriviaClock(clock, 10_000, 180, true);
		expect(event).toBe('timeout');
	});

	it('allows two seconds to buzz after the final word', () => {
		let clock = initialTriviaClock(['uno']);
		[clock] = advanceTriviaClock(clock, 1_000, 120);
		expect(clock.phase).toBe('grace');
		let event;
		[clock, event] = advanceTriviaClock(clock, 1_999, 120);
		expect(event).toBe('none');
		[clock, event] = advanceTriviaClock(clock, 1, 120);
		expect(event).toBe('no_buzz');
	});
});
