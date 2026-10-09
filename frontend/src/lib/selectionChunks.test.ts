import { describe, expect, it } from 'vitest';
import type { SentenceTranslation, Token } from '$lib/gen/text/v1/text_pb';
import { sentenceSegments, visibleChunks } from './selectionChunks';

const tok = (position: number, start: number, end: number) => ({ position, start, end }) as Token;
const chunk = (tokenStart: number, tokenEnd: number, targetStart: number, targetEnd: number) => ({
	tokenStart,
	tokenEnd,
	targetStart,
	targetEnd
});

// "Se le notaba cansado." -> "You could see he was tired."
// Sentence starts at offset 10 in the document, so token offsets are absolute.
const sentence = {
	position: 0,
	sourceStart: 10,
	sourceEnd: 31,
	tokenStart: 0,
	tokenEnd: 4,
	sourceText: 'Se le notaba cansado.',
	translation: 'You could see he was tired.',
	chunks: [chunk(0, 2, 0, 13), chunk(3, 3, 14, 26)]
} as unknown as SentenceTranslation;
const tokens = [tok(0, 10, 12), tok(1, 13, 15), tok(2, 16, 22), tok(3, 23, 30), tok(4, 30, 31)];

describe('visibleChunks', () => {
	it('returns only chunks the selection touches, with source and target text', () => {
		const got = visibleChunks([sentence], tokens, { lo: 3, hi: 3 });
		expect(got.map((v) => [v.source, v.target])).toEqual([['cansado', 'he was tired']]);
	});

	it('keeps whole chunks that the selection only partly covers', () => {
		const got = visibleChunks([sentence], tokens, { lo: 1, hi: 3 });
		expect(got.map((v) => v.source)).toEqual(['Se le notaba', 'cansado']);
		expect(got[0].target).toBe('You could see');
	});

	it('is empty without a range or without alignment', () => {
		expect(visibleChunks([sentence], tokens, null)).toEqual([]);
		const bare = { ...sentence, chunks: [] } as unknown as SentenceTranslation;
		expect(visibleChunks([bare], tokens, { lo: 0, hi: 4 })).toEqual([]);
	});

	it('slices by codepoint, not UTF-16 unit', () => {
		const emoji = {
			...sentence,
			translation: '😀 hi there',
			chunks: [chunk(0, 0, 2, 4)]
		} as unknown as SentenceTranslation;
		expect(visibleChunks([emoji], tokens, { lo: 0, hi: 0 })[0].target).toBe('hi');
	});
});

describe('sentenceSegments', () => {
	it('marks chunk spans and keeps the rest plain', () => {
		const visible = visibleChunks([sentence], tokens, { lo: 3, hi: 3 });
		expect(sentenceSegments(sentence, visible)).toEqual([
			{ text: 'You could see ', chunk: null },
			{ text: 'he was tired', chunk: 0 },
			{ text: '.', chunk: null }
		]);
	});

	it('ignores overlapping spans', () => {
		const messy = { ...sentence, chunks: [chunk(0, 2, 0, 13), chunk(3, 3, 5, 26)] } as unknown as SentenceTranslation;
		const visible = visibleChunks([messy], tokens, { lo: 0, hi: 4 });
		expect(sentenceSegments(messy, visible).filter((s) => s.chunk !== null)).toHaveLength(1);
	});
});
