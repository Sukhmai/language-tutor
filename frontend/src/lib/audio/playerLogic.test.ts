import { describe, expect, it } from 'vitest';
import {
	atWindowEnd,
	downsamplePeaks,
	formatTime,
	fractionToTime,
	skipTarget,
	stepSpeed,
	wordRange
} from './playerLogic';

describe('formatTime', () => {
	it('shows tenths in the full layout and whole seconds in compact', () => {
		expect(formatTime(1.46, true)).toBe('0:01.4');
		expect(formatTime(65.9, false)).toBe('1:05');
		expect(formatTime(-3, true)).toBe('0:00.0');
	});
});

describe('stepSpeed', () => {
	it('walks the list and stops at the ends', () => {
		expect(stepSpeed(1, 1)).toBe(1.25);
		expect(stepSpeed(1.25, 1)).toBe(1.25);
		expect(stepSpeed(0.5, -1)).toBe(0.5);
		expect(stepSpeed(0.75, -1)).toBe(0.6);
	});
});

describe('skipTarget / fractionToTime', () => {
	it('clamps to the clip', () => {
		expect(skipTarget(1, -2, 0, 4)).toBe(0);
		expect(skipTarget(3, 2, 0, 4)).toBe(4);
		expect(fractionToTime(0.5, 10, 14)).toBe(12);
		expect(fractionToTime(2, 10, 14)).toBe(14);
	});
});

describe('atWindowEnd', () => {
	const window = { start: 1, end: 2 };
	it('continues, loops or stops', () => {
		expect(atWindowEnd(1.5, window, false)).toBe('continue');
		expect(atWindowEnd(2, window, true)).toBe('restart');
		expect(atWindowEnd(2, window, false)).toBe('stop');
	});
});

describe('wordRange', () => {
	it('pads by -40ms/+60ms and clamps to the clip', () => {
		const r = wordRange(1, 1.5, 0, 4);
		expect(r.start).toBeCloseTo(0.96);
		expect(r.end).toBeCloseTo(1.56);
		expect(wordRange(0.01, 3.99, 0, 4)).toEqual({ start: 0, end: 4 });
	});
});

describe('downsamplePeaks', () => {
	it('keeps the loudest peak per bucket', () => {
		expect(downsamplePeaks([1, 9, 2, 3], 2)).toEqual([9, 3]);
		expect(downsamplePeaks([1, 2], 4)).toEqual([1, 2]);
	});
});
