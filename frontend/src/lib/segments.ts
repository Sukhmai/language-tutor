import type { Token } from '$lib/gen/text/v1/text_pb';

export type Segment = { type: 'token'; token: Token } | { type: 'gap'; text: string };

/**
 * Token start/end are documented as UTF-8 byte offsets, but the analyzer
 * (spaCy, via Python string indices) actually emits Unicode codepoint
 * offsets. Codepoint index equals JS's UTF-16 index for every BMP
 * character, which covers all of Spanish, so plain string slicing is
 * correct here even though it wouldn't match true byte offsets.
 */
export function buildSegments(content: string, tokens: Token[]): Segment[] {
	const segments: Segment[] = [];

	let cursor = 0;
	for (const token of tokens) {
		if (token.start > cursor) {
			segments.push({ type: 'gap', text: content.slice(cursor, token.start) });
		}
		segments.push({ type: 'token', token });
		cursor = token.end;
	}
	if (cursor < content.length) {
		segments.push({ type: 'gap', text: content.slice(cursor) });
	}

	return segments;
}

/**
 * Groups a flat segment list into paragraphs, splitting on the blank-line
 * breaks the transcript segmenter inserts between sentences/speaker turns
 * (`backend/internal/text/segmenter_client.go`). Those breaks land inside
 * `gap` segments as literal "\n\n" runs; splitting them here turns the
 * single inline flow into one block per paragraph, giving each a DOM node
 * a margin gutter (e.g. a per-paragraph seek control) can attach to.
 */
export function buildParagraphs(segments: Segment[]): Segment[][] {
	const paragraphs: Segment[][] = [[]];

	for (const segment of segments) {
		if (segment.type !== 'gap' || !/\n{2,}/.test(segment.text)) {
			paragraphs[paragraphs.length - 1].push(segment);
			continue;
		}

		const pieces = segment.text.split(/\n{2,}/);
		pieces.forEach((piece, i) => {
			if (piece) paragraphs[paragraphs.length - 1].push({ type: 'gap', text: piece });
			if (i < pieces.length - 1) paragraphs.push([]);
		});
	}

	return paragraphs.filter((paragraph) => paragraph.length > 0);
}

/** Token positions contained in a paragraph, in document order. */
export function paragraphTokenPositions(paragraph: Segment[]): number[] {
	return paragraph
		.filter((segment): segment is { type: 'token'; token: Token } => segment.type === 'token')
		.map((segment) => segment.token.position);
}

function firstTokenPosition(paragraph: Segment[]): number | null {
	for (const segment of paragraph) if (segment.type === 'token') return segment.token.position;
	return null;
}

/**
 * Splits paragraphs so each boundary token position starts a paragraph of
 * its own. Video excerpts are sentence-aligned but can start or end inside
 * a transcript paragraph; splitting there lets an excerpt's paragraphs be
 * wrapped as one group. Gaps before the boundary token stay with the
 * preceding piece.
 */
export function splitParagraphsAt(paragraphs: Segment[][], boundaries: number[]): Segment[][] {
	if (boundaries.length === 0) return paragraphs;
	const at = new Set(boundaries);
	const out: Segment[][] = [];
	for (const paragraph of paragraphs) {
		let current: Segment[] = [];
		let hasToken = false;
		for (const segment of paragraph) {
			if (segment.type === 'token' && hasToken && at.has(segment.token.position)) {
				out.push(current);
				current = [];
			}
			if (segment.type === 'token') hasToken = true;
			current.push(segment);
		}
		if (current.length > 0) out.push(current);
	}
	return out;
}

export type ParagraphRange = { tokenStart: number; tokenEnd: number };

export type ParagraphBlock<R extends ParagraphRange> =
	| { range: null; indices: number[] }
	| { range: R; indices: number[] };

/**
 * Groups consecutive paragraphs into blocks: a paragraph whose first token
 * falls inside a range (inclusive) joins that range's block; every other
 * paragraph is a block of its own. Ranges must not overlap.
 */
export function groupParagraphs<R extends ParagraphRange>(
	paragraphs: Segment[][],
	ranges: R[]
): ParagraphBlock<R>[] {
	const blocks: ParagraphBlock<R>[] = [];
	paragraphs.forEach((paragraph, index) => {
		const first = firstTokenPosition(paragraph);
		const range =
			first === null ? null : (ranges.find((r) => first >= r.tokenStart && first <= r.tokenEnd) ?? null);
		const last = blocks.at(-1);
		if (range && last && last.range === range) {
			last.indices.push(index);
		} else if (range) {
			blocks.push({ range, indices: [index] });
		} else if (first === null && last && last.range) {
			// A token-less fragment (stray punctuation gap) stays with its group.
			last.indices.push(index);
		} else {
			blocks.push({ range: null, indices: [index] });
		}
	});
	return blocks;
}
