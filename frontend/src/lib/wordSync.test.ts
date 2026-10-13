import { describe, expect, it } from 'vitest';
import { buildWordIndex, speakingPosition } from './wordSync';

const index = buildWordIndex(
	new Map([
		[5, { startMillis: 1000, endMillis: 1200 }],
		[2, { startMillis: 100, endMillis: 400 }],
		[7, { startMillis: 1500, endMillis: 1500 }]
	])
);

describe('speakingPosition', () => {
	it('is null before the first word', () => {
		expect(speakingPosition(index, 50)).toBeNull();
	});
	it('picks the last word started, ordered by time not position', () => {
		expect(speakingPosition(index, 100)).toBe(2);
		expect(speakingPosition(index, 1100)).toBe(5);
	});
	it('holds through a short pause but clears after a long one', () => {
		expect(speakingPosition(index, 900)).toBe(2); // 500ms after end of word 2
		const gap = buildWordIndex(new Map([[1, { startMillis: 0, endMillis: 100 }]]));
		expect(speakingPosition(gap, 700)).toBe(1);
		expect(speakingPosition(gap, 701)).toBeNull();
	});
	it('handles zero-duration words', () => {
		expect(speakingPosition(index, 1500)).toBe(7);
	});
	it('empty index is null', () => {
		expect(speakingPosition(buildWordIndex(null), 1000)).toBeNull();
	});
});
