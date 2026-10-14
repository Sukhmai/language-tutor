// Native-language transcript mode. A text's sentence translations (in the
// learner's native language) carry meaning-unit chunks that map source tokens
// to ranges of the translation. This turns them into what the reader renders:
// aligned chunks the learner can hover (resolving to a source token), plain
// text between them, and a whole-sentence fallback where alignment is missing.

export interface NativeChunk {
	tokenStart: number;
	tokenEnd: number;
	targetStart: number;
	targetEnd: number;
}

export interface NativeSentence {
	position: number;
	tokenStart: number;
	tokenEnd: number;
	sourceText: string;
	translation: string;
	chunks: NativeChunk[];
}

export type NativeSegment =
	/** an aligned meaning unit: hovering resolves to a token of the video's language */
	| { type: 'chunk'; text: string; tokenStart: number; tokenEnd: number }
	/** text between chunks */
	| { type: 'gap'; text: string }
	/** a sentence with no usable alignment: shown whole, with its source on hover */
	| { type: 'sentence'; text: string; sourceText: string };

/**
 * A sentence as render segments. Targets are half-open codepoint ranges into
 * the translation (see TranslationChunk). Anything that doesn't line up --
 * no chunks, out-of-range or overlapping targets -- falls back to the whole
 * sentence rather than rendering a partial, misleading alignment.
 */
export function nativeSegments(sentence: NativeSentence): NativeSegment[] {
	const whole: NativeSegment = {
		type: 'sentence',
		text: sentence.translation,
		sourceText: sentence.sourceText
	};
	const chars = Array.from(sentence.translation);
	const chunks = [...sentence.chunks].sort((a, b) => a.targetStart - b.targetStart);
	if (chunks.length === 0) return [whole];

	let cursor = 0;
	for (const c of chunks) {
		const valid =
			c.targetStart >= cursor &&
			c.targetEnd > c.targetStart &&
			c.targetEnd <= chars.length &&
			c.tokenEnd >= c.tokenStart;
		if (!valid) return [whole];
		cursor = c.targetEnd;
	}

	const out: NativeSegment[] = [];
	cursor = 0;
	for (const c of chunks) {
		if (c.targetStart > cursor) {
			out.push({ type: 'gap', text: chars.slice(cursor, c.targetStart).join('') });
		}
		out.push({
			type: 'chunk',
			text: chars.slice(c.targetStart, c.targetEnd).join(''),
			tokenStart: c.tokenStart,
			tokenEnd: c.tokenEnd
		});
		cursor = c.targetEnd;
	}
	if (cursor < chars.length) out.push({ type: 'gap', text: chars.slice(cursor).join('') });
	return out;
}

/**
 * The sentences that belong to a paragraph, given the token positions it
 * contains. A sentence belongs to the paragraph holding its first token.
 */
export function sentencesForParagraph(
	positions: number[],
	sentences: NativeSentence[]
): NativeSentence[] {
	if (positions.length === 0) return [];
	const set = new Set(positions);
	return sentences.filter((s) => set.has(s.tokenStart));
}

const HEAD_PRIORITY = ['NOUN', 'PROPN', 'VERB', 'ADJ', 'ADV'];

/**
 * Which source token a multi-token chunk stands for: the first content word
 * (noun, then verb, adjective, adverb), else the first non-punctuation token.
 * "flea market" is one chunk whose card is the head noun's.
 */
export function headTokenPosition(
	tokens: { position: number; pos: string }[],
	start: number,
	end: number
): number | null {
	const inRange = tokens.filter((t) => t.position >= start && t.position <= end);
	for (const pos of HEAD_PRIORITY) {
		const hit = inRange.find((t) => t.pos === pos);
		if (hit) return hit.position;
	}
	return inRange.find((t) => t.pos !== 'PUNCT')?.position ?? inRange[0]?.position ?? null;
}

/**
 * Whether the transcript switch applies: the text has sentence translations
 * into a language other than its own. The translation language is whatever
 * "I speak" was when the text was translated; it is shown as-is even if the
 * learner has since changed that setting.
 */
export function canShowNative(text: {
	language: string;
	targetLanguage: string;
	sentenceCount: number;
}): boolean {
	return text.sentenceCount > 0 && text.language !== text.targetLanguage;
}

/** The words of a chunk's source range, punctuation excluded, in order. */
export function chunkWords<T extends { position: number; pos: string }>(
	tokens: T[],
	start: number,
	end: number
): T[] {
	return tokens.filter((t) => t.position >= start && t.position <= end && t.pos !== 'PUNCT');
}

/**
 * The words as they read in the video: from the first word's start to the
 * last word's end, so spacing and inner punctuation match the source.
 */
export function chunkPhrase(
	content: string,
	words: { start: number; end: number }[]
): string {
	if (words.length === 0) return '';
	return content.slice(words[0].start, words[words.length - 1].end);
}
