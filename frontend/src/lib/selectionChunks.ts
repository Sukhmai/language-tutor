// Pure helpers behind the Translate card's aligned-chunk view: which chunks a
// selection touches, the source/target text each one covers, and how the full
// sentence splits into linked and plain runs. Kept out of the component so the
// offset arithmetic (codepoints, not UTF-16 units) is unit-testable.

import type { SentenceTranslation, Token, TranslationChunk } from '$lib/gen/text/v1/text_pb';

export type TokenRange = { lo: number; hi: number };

export type VisibleChunk = {
	sentence: SentenceTranslation;
	chunk: TranslationChunk;
	/** The chunk's source words as written, sliced from the sentence text. */
	source: string;
	/** The chunk's words in the translation. */
	target: string;
};

export type SentenceSegment = {
	text: string;
	/** Index into the visible-chunk list, or null for text outside any chunk. */
	chunk: number | null;
};

/** Slice by codepoint: proto offsets count them, JS string indices do not. */
function cut(text: string, start: number, end: number): string {
	return Array.from(text).slice(start, end).join('');
}

/**
 * The chunks to show for a selection: those that intersect `range`, in
 * document order, across every intersecting sentence. Sentences with no
 * alignment contribute nothing (the card shows their plain translation).
 */
export function visibleChunks(
	sentences: SentenceTranslation[],
	tokens: Token[],
	range: TokenRange | null
): VisibleChunk[] {
	if (!range) return [];
	const byPosition = new Map(tokens.map((t) => [t.position, t]));
	const out: VisibleChunk[] = [];
	for (const sentence of sentences) {
		if (sentence.tokenStart > range.hi || sentence.tokenEnd < range.lo) continue;
		for (const chunk of sentence.chunks) {
			if (chunk.tokenStart > range.hi || chunk.tokenEnd < range.lo) continue;
			const first = byPosition.get(chunk.tokenStart);
			const last = byPosition.get(chunk.tokenEnd);
			if (!first || !last) continue;
			out.push({
				sentence,
				chunk,
				source: cut(sentence.sourceText, first.start - sentence.sourceStart, last.end - sentence.sourceStart),
				target: cut(sentence.translation, chunk.targetStart, chunk.targetEnd)
			});
		}
	}
	return out;
}

/**
 * Split one sentence's translation into runs, marking the spans owned by a
 * visible chunk. Overlapping or out-of-range spans are skipped rather than
 * trusted, so a bad record degrades to plain text instead of garbled output.
 */
export function sentenceSegments(sentence: SentenceTranslation, visible: VisibleChunk[]): SentenceSegment[] {
	const spans = visible
		.map((v, index) => ({ index, start: v.chunk.targetStart, end: v.chunk.targetEnd, owner: v.sentence }))
		.filter((s) => s.owner === sentence)
		.sort((a, b) => a.start - b.start);

	const total = Array.from(sentence.translation).length;
	const segments: SentenceSegment[] = [];
	let cursor = 0;
	for (const span of spans) {
		if (span.start < cursor || span.end <= span.start || span.end > total) continue;
		if (span.start > cursor) segments.push({ text: cut(sentence.translation, cursor, span.start), chunk: null });
		segments.push({ text: cut(sentence.translation, span.start, span.end), chunk: span.index });
		cursor = span.end;
	}
	if (cursor < total) segments.push({ text: cut(sentence.translation, cursor, total), chunk: null });
	return segments;
}
