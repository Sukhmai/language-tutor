import type { ArcItem } from '$lib/SessionArc.svelte';

// Derives the thread page's excerpt entrypoints (transcript brackets, the
// study panel card, the strip under the video) from the video's suggested
// excerpts and the learner's sets on it.

export type ExcerptRange = {
	tokenStart: number;
	tokenEnd: number;
	startMillis: number;
	endMillis: number;
	hasAudio: boolean;
	text: string;
};

// The subset of practice.v1.SetSummary this needs.
export type ExcerptSet = {
	setId: string;
	status: string;
	tokenStart: number;
	tokenEnd: number;
	startMillis: number;
	endMillis: number;
	hasAudio: boolean;
	excerpt: string;
	correctCount: number;
	gradedCount: number;
	items: { section: string; outcome: string }[];
};

export type ExcerptState = 'done' | 'next' | 'later';

export type ExcerptEntry = ExcerptRange & {
	// 1-based, in video order.
	number: number;
	state: ExcerptState;
	// The latest completed set on exactly this range.
	done?: { setId: string; correct: number; graded: number; items: ArcItem[] };
	// An unfinished set on exactly this range, resumed instead of restarted.
	activeSetId?: string;
};

// Every set is ten items around 3–5 minutes (see videopractice.Plan).
export const EXCERPT_MINUTES = 4;

const rangeKey = (r: { tokenStart: number; tokenEnd: number }) => `${r.tokenStart}:${r.tokenEnd}`;
const overlaps = (a: { tokenStart: number; tokenEnd: number }, b: { tokenStart: number; tokenEnd: number }) =>
	a.tokenStart <= b.tokenEnd && b.tokenStart <= a.tokenEnd;

/**
 * Suggestions are recomputed on every load, so a range the learner already
 * practiced may not be among them. Entries are the union of completed-set
 * ranges and the suggestions that don't overlap one, in video order; the
 * first undone entry is "next". sets must be newest first (ListSets order).
 */
export function buildExcerptEntries(suggestions: ExcerptRange[], sets: ExcerptSet[]): ExcerptEntry[] {
	const done: ExcerptEntry[] = [];
	for (const set of sets) {
		if (set.status !== 'completed' || set.tokenEnd < set.tokenStart) continue;
		if (done.some((d) => overlaps(d, set))) continue; // an older set on the same passage
		done.push({
			tokenStart: set.tokenStart,
			tokenEnd: set.tokenEnd,
			startMillis: set.startMillis,
			endMillis: set.endMillis,
			hasAudio: set.hasAudio,
			text: set.excerpt,
			number: 0,
			state: 'done',
			done: {
				setId: set.setId,
				correct: set.correctCount,
				graded: set.gradedCount,
				items: set.items.map((i) => ({ section: i.section, completed: true, outcome: i.outcome }))
			}
		});
	}
	const active = new Map<string, string>();
	for (const set of sets) {
		if (set.status === 'active' && !active.has(rangeKey(set))) active.set(rangeKey(set), set.setId);
	}
	const open: ExcerptEntry[] = suggestions
		.filter((s) => !done.some((d) => overlaps(d, s)))
		.map((s) => ({ ...s, number: 0, state: 'later' as ExcerptState, activeSetId: active.get(rangeKey(s)) }));

	const entries = [...done, ...open].sort((a, b) => a.tokenStart - b.tokenStart);
	let nextAssigned = false;
	entries.forEach((entry, i) => {
		entry.number = i + 1;
		if (entry.state !== 'done' && !nextAssigned) {
			entry.state = 'next';
			nextAssigned = true;
		}
	});
	return entries;
}

export function nextEntry(entries: ExcerptEntry[]): ExcerptEntry | undefined {
	return entries.find((e) => e.state === 'next');
}

export function doneCount(entries: ExcerptEntry[]): number {
	return entries.filter((e) => e.state === 'done').length;
}
