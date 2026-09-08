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
