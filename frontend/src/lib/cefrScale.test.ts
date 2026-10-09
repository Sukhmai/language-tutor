import { describe, expect, it } from 'vitest';
import { bandIndex, buildBands, pos01, shortCount } from './cefrScale';

const markers = [
	{ level: 'B1', wordCount: 2000 },
	{ level: 'A1', wordCount: 500 },
	{ level: 'A2', wordCount: 1000 }
];

describe('cefrScale', () => {
	const bands = buildBands(markers, 'Pre-A1');

	it('adds a pre-level band and sorts markers', () => {
		expect(bands.map((b) => b.level)).toEqual(['Pre-A1', 'A1', 'A2', 'B1']);
		expect(bands[0]).toMatchObject({ lo: 0, hi: 500 });
		expect(bands[3]).toMatchObject({ lo: 2000, hi: 3000 });
	});

	it('gives every band equal height', () => {
		expect(pos01(bands, 0)).toBe(0);
		expect(pos01(bands, 500)).toBeCloseTo(0.25);
		expect(pos01(bands, 1000)).toBeCloseTo(0.5);
		expect(pos01(bands, 2000)).toBeCloseTo(0.75);
		expect(pos01(bands, 750)).toBeCloseTo(0.375);
	});

	it('clamps above the top band and handles no markers', () => {
		expect(pos01(bands, 99999)).toBe(1);
		expect(buildBands([], 'Pre-A1')).toEqual([]);
		expect(pos01([], 100)).toBe(0);
	});

	it('finds the containing band', () => {
		expect(bandIndex(bands, 499)).toBe(0);
		expect(bandIndex(bands, 500)).toBe(1);
		expect(bandIndex(bands, 5000)).toBe(3);
	});

	it('abbreviates counts', () => {
		expect(shortCount(3412)).toBe('3.4k');
		expect(shortCount(2600)).toBe('2.6k');
		expect(shortCount(850)).toBe('850');
	});
});
