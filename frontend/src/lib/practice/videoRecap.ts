// Pure helpers for the video set recap (/practice/video/[setId]/recap).

export type PassageMark = { surface: string; tier: string };
export type PassageSegment = { text: string; tier?: string };

const LETTER = /[\p{L}\p{N}]/u;

function isBoundary(text: string, index: number): boolean {
	return index < 0 || index >= text.length || !LETTER.test(text[index]);
}

// Splits the excerpt so each practiced word can be underlined in its tier
// colour. Each mark claims the first whole-word occurrence of its surface
// not already claimed; a surface that can't be found is skipped.
export function passageSegments(text: string, marks: PassageMark[]): PassageSegment[] {
	const spans: { start: number; end: number; tier: string }[] = [];
	const lower = text.toLocaleLowerCase();
	for (const mark of marks) {
		const needle = mark.surface.toLocaleLowerCase();
		if (needle === '') continue;
		let from = 0;
		for (;;) {
			const at = lower.indexOf(needle, from);
			if (at === -1) break;
			const end = at + needle.length;
			const free = spans.every((s) => end <= s.start || at >= s.end);
			if (free && isBoundary(text, at - 1) && isBoundary(text, end)) {
				spans.push({ start: at, end, tier: mark.tier });
				break;
			}
			from = at + 1;
		}
	}
	spans.sort((a, b) => a.start - b.start);
	const out: PassageSegment[] = [];
	let cursor = 0;
	for (const span of spans) {
		if (span.start > cursor) out.push({ text: text.slice(cursor, span.start) });
		out.push({ text: text.slice(span.start, span.end), tier: span.tier });
		cursor = span.end;
	}
	if (cursor < text.length) out.push({ text: text.slice(cursor) });
	return out;
}

const TIER_RANK: Record<string, number> = { new: 0, learning: 1, familiar: 2, strong: 3, known: 4 };

export function tierDirection(from: string, to: string): 'up' | 'down' | 'held' {
	const a = TIER_RANK[from] ?? 1;
	const b = TIER_RANK[to] ?? 1;
	return b > a ? 'up' : b < a ? 'down' : 'held';
}

export function parseJSON<T>(json: string): T | null {
	if (!json) return null;
	try {
		return JSON.parse(json) as T;
	} catch {
		return null;
	}
}
