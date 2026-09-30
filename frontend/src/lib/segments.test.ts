import { describe, expect, it } from 'vitest';
import type { Token } from '$lib/gen/text/v1/text_pb';
import { groupParagraphs, splitParagraphsAt, type Segment } from './segments';

const tok = (position: number): Segment => ({ type: 'token', token: { position } as Token });
const gap = (text: string): Segment => ({ type: 'gap', text });
const positions = (paragraphs: Segment[][]) =>
	paragraphs.map((p) => p.filter((s) => s.type === 'token').map((s) => (s.type === 'token' ? s.token.position : -1)));

describe('splitParagraphsAt', () => {
	it('starts a new paragraph at each boundary token', () => {
		const paragraphs = [[tok(0), gap(' '), tok(1), gap(' '), tok(2), gap(' '), tok(3)], [tok(4), tok(5)]];
		expect(positions(splitParagraphsAt(paragraphs, [2, 5]))).toEqual([[0, 1], [2, 3], [4], [5]]);
	});

	it('does not split at a paragraph’s own first token', () => {
		expect(positions(splitParagraphsAt([[tok(0), tok(1)], [tok(2)]], [0, 2]))).toEqual([[0, 1], [2]]);
	});
});

describe('groupParagraphs', () => {
	it('wraps paragraphs inside a range and leaves the rest plain', () => {
		const paragraphs = [[tok(0)], [tok(2)], [tok(3)], [tok(6)], [tok(8)]];
		const a = { tokenStart: 2, tokenEnd: 5 };
		const b = { tokenStart: 8, tokenEnd: 9 };
		expect(groupParagraphs(paragraphs, [a, b])).toEqual([
			{ range: null, indices: [0] },
			{ range: a, indices: [1, 2] },
			{ range: null, indices: [3] },
			{ range: b, indices: [4] }
		]);
	});
});
