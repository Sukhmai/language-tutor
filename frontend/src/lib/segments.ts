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
