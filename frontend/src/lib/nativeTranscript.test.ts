import { describe, expect, it } from 'vitest';
import {
	canShowNative,
	chunkPhrase,
	chunkWords,
	headTokenPosition,
	nativeSegments,
	sentencesForParagraph,
	type NativeSentence
} from './nativeTranscript';

const sentence = (translation: string, chunks: NativeSentence['chunks']): NativeSentence => ({
	position: 0,
	tokenStart: 0,
	tokenEnd: 9,
	sourceText: 'Am Wochenende gehen wir zum Flohmarkt.',
	translation,
	chunks
});

describe('nativeSegments', () => {
	it('splits a translation into chunks and the plain text between them', () => {
		const s = sentence('On the weekend we go to the flea market.', [
			{ tokenStart: 0, tokenEnd: 1, targetStart: 0, targetEnd: 14 },
			{ tokenStart: 2, tokenEnd: 3, targetStart: 15, targetEnd: 20 },
			{ tokenStart: 4, tokenEnd: 6, targetStart: 21, targetEnd: 39 }
		]);
		expect(nativeSegments(s)).toEqual([
			{ type: 'chunk', text: 'On the weekend', tokenStart: 0, tokenEnd: 1 },
			{ type: 'gap', text: ' ' },
			{ type: 'chunk', text: 'we go', tokenStart: 2, tokenEnd: 3 },
			{ type: 'gap', text: ' ' },
			{ type: 'chunk', text: 'to the flea market', tokenStart: 4, tokenEnd: 6 },
			{ type: 'gap', text: '.' }
		]);
	});

	it('orders chunks by target position when the languages reorder', () => {
		const s = sentence('ab cd', [
			{ tokenStart: 0, tokenEnd: 0, targetStart: 3, targetEnd: 5 },
			{ tokenStart: 1, tokenEnd: 1, targetStart: 0, targetEnd: 2 }
		]);
		const chunks = nativeSegments(s).filter((x) => x.type === 'chunk');
		expect(chunks.map((c) => c.text)).toEqual(['ab', 'cd']);
	});

	it('counts codepoints, not UTF-16 units', () => {
		const s = sentence('😀 ok', [{ tokenStart: 0, tokenEnd: 0, targetStart: 2, targetEnd: 4 }]);
		const [gap, chunk] = nativeSegments(s);
		expect(gap).toEqual({ type: 'gap', text: '😀 ' });
		expect(chunk).toMatchObject({ type: 'chunk', text: 'ok' });
	});

	it('falls back to the whole sentence without chunks', () => {
		expect(nativeSegments(sentence('Hello.', []))).toEqual([
			{ type: 'sentence', text: 'Hello.', sourceText: 'Am Wochenende gehen wir zum Flohmarkt.' }
		]);
	});

	it('falls back rather than render a broken alignment', () => {
		const overlap = sentence('abcdef', [
			{ tokenStart: 0, tokenEnd: 0, targetStart: 0, targetEnd: 4 },
			{ tokenStart: 1, tokenEnd: 1, targetStart: 3, targetEnd: 6 }
		]);
		const outOfRange = sentence('abc', [{ tokenStart: 0, tokenEnd: 0, targetStart: 0, targetEnd: 9 }]);
		expect(nativeSegments(overlap)[0].type).toBe('sentence');
		expect(nativeSegments(outOfRange)[0].type).toBe('sentence');
	});
});

describe('sentencesForParagraph', () => {
	it('assigns a sentence to the paragraph holding its first token', () => {
		const a = { ...sentence('a', []), tokenStart: 0, tokenEnd: 4 };
		const b = { ...sentence('b', []), tokenStart: 5, tokenEnd: 9 };
		expect(sentencesForParagraph([0, 1, 2, 3, 4], [a, b])).toEqual([a]);
		expect(sentencesForParagraph([5, 6, 7, 8, 9], [a, b])).toEqual([b]);
	});
});

describe('headTokenPosition', () => {
	const tokens = [
		{ position: 4, pos: 'ADP' },
		{ position: 5, pos: 'DET' },
		{ position: 6, pos: 'NOUN' },
		{ position: 7, pos: 'PUNCT' }
	];
	it('prefers the noun in a multi-word chunk', () => {
		expect(headTokenPosition(tokens, 4, 6)).toBe(6);
	});
	it('falls back to the first non-punctuation token', () => {
		expect(headTokenPosition(tokens, 4, 5)).toBe(4);
	});
	it('returns null for an empty range', () => {
		expect(headTokenPosition(tokens, 20, 21)).toBeNull();
	});
});

describe('canShowNative', () => {
	const text = { language: 'de', targetLanguage: 'en', sentenceCount: 3 };
	it('applies to a text with translations into another language', () => {
		expect(canShowNative(text)).toBe(true);
	});
	it('applies whatever language the learner currently speaks', () => {
		expect(canShowNative({ language: 'en', targetLanguage: 'es', sentenceCount: 3 })).toBe(true);
	});
	it('does not apply when the translation is in the text language', () => {
		expect(canShowNative({ ...text, language: 'en' })).toBe(false);
	});
	it('does not apply without sentence translations', () => {
		expect(canShowNative({ ...text, sentenceCount: 0 })).toBe(false);
	});
});
