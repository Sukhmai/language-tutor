import type { LibraryVideo as LibraryVideoProto } from '$lib/gen/practice/v1/practice_pb';
import { buildExcerptEntries } from './excerpts';
import { extractVideoId } from '../youtubeId';

// The practice hub's video library, derived from practice.v1.ListVideos with
// the thread page's excerpt merge (buildExcerptEntries). Plain data so it
// crosses the server-load boundary.

// done: a completed set; active: an unfinished set, resumed in the runner;
// next: the first undone excerpt with no set; later: the rest.
export type LibraryExcerptState = 'done' | 'active' | 'next' | 'later';

export type LibraryExcerpt = {
	// 1-based, in video order.
	index: number;
	tokenStart: number;
	tokenEnd: number;
	startMillis: number;
	endMillis: number;
	hasAudio: boolean;
	firstLine: string;
	state: LibraryExcerptState;
	// done: correct out of graded. active: graded so far out of the set.
	correct?: number;
	answered?: number;
	// The completed set (done) or the unfinished one (active).
	setId?: string;
};

export type LibraryVideo = {
	threadId: string;
	textId: string;
	title: string;
	videoId: string | null;
	durationMillis: number;
	// Latest completed/started set, or '' when never practised.
	lastPracticedAt: string;
	createdAt: string;
	wordsMovedUp: number;
	processing: boolean;
	excerpts: LibraryExcerpt[];
	// Every non-abandoned set on the video, for the rail's excerpt labels
	// (older sets on a range the latest set superseded still need a number).
	sets: { setId: string; tokenStart: number; tokenEnd: number; completedAt: string; movesUp: number }[];
};

// Every set is ten cards (videopractice.Plan); an active excerpt's progress
// and a done excerpt's score are both out of ten.
export const SET_SIZE = 10;
// A done excerpt at or above this reads green, below it amber.
export const GOOD_SCORE = 7;
// The hub's daily goal, in excerpts.
export const EXCERPTS_PER_DAY = 3;

/** The excerpt's opening sentence, for the Continue card's quote. */
export function firstLine(text: string): string {
	const trimmed = text.trim().replace(/\s+/g, ' ');
	const match = trimmed.match(/^.*?[.!?…](?=\s|$)/u);
	return match ? match[0] : trimmed;
}

export function toLibraryVideo(v: LibraryVideoProto): LibraryVideo {
	const entries = buildExcerptEntries(v.suggestions, v.sets);
	const excerpts = entries.map((e): LibraryExcerpt => {
		const base = {
			index: e.number,
			tokenStart: e.tokenStart,
			tokenEnd: e.tokenEnd,
			startMillis: e.startMillis,
			endMillis: e.endMillis,
			hasAudio: e.hasAudio,
			firstLine: firstLine(e.text)
		};
		if (e.done) return { ...base, state: 'done', correct: e.done.correct, answered: e.done.graded, setId: e.done.setId };
		if (e.activeSetId) {
			const set = v.sets.find((s) => s.setId === e.activeSetId);
			return { ...base, state: 'active', answered: set?.gradedCount ?? 0, setId: e.activeSetId };
		}
		return { ...base, state: e.state };
	});
	let lastPracticedAt = '';
	for (const s of v.sets) {
		const ts = s.completedAt || s.createdAt;
		if (ts > lastPracticedAt) lastPracticedAt = ts;
	}
	return {
		threadId: v.threadId,
		textId: v.textId,
		title: v.title,
		videoId: extractVideoId(v.url),
		durationMillis: v.durationMillis,
		lastPracticedAt,
		createdAt: v.createdAt,
		wordsMovedUp: v.sets.reduce((sum, s) => sum + s.movesUp, 0),
		processing: v.processing,
		excerpts,
		sets: v.sets.map((s) => ({
			setId: s.setId,
			tokenStart: s.tokenStart,
			tokenEnd: s.tokenEnd,
			completedAt: s.completedAt,
			movesUp: s.movesUp
		}))
	};
}

export type VideoBucket = 'progress' | 'new' | 'done' | 'processing';

export function videoBucket(v: LibraryVideo): VideoBucket {
	if (v.processing || v.excerpts.length === 0) return 'processing';
	const done = v.excerpts.filter((e) => e.state === 'done').length;
	if (done === v.excerpts.length) return 'done';
	if (done > 0 || v.excerpts.some((e) => e.state === 'active')) return 'progress';
	return 'new';
}

export type LibraryFilter = 'all' | 'progress' | 'new' | 'done';
export const LIBRARY_FILTERS: LibraryFilter[] = ['all', 'progress', 'new', 'done'];

export function readLibraryFilter(value: string | null): LibraryFilter {
	return LIBRARY_FILTERS.includes(value as LibraryFilter) ? (value as LibraryFilter) : 'all';
}

// Processing videos appear under All only.
export function matchesFilter(v: LibraryVideo, filter: LibraryFilter): boolean {
	return filter === 'all' || videoBucket(v) === filter;
}

export type VideoStats = { done: number; total: number; avg: number | null; words: number };

export function videoStats(v: LibraryVideo): VideoStats {
	const done = v.excerpts.filter((e) => e.state === 'done');
	const avg = done.length ? done.reduce((sum, e) => sum + (e.correct ?? 0), 0) / done.length : null;
	return { done: done.length, total: v.excerpts.length, avg, words: v.wordsMovedUp };
}

/** The excerpt a card's primary action opens: the unfinished one, else the next. */
export function actionExcerpt(v: LibraryVideo): LibraryExcerpt | undefined {
	return v.excerpts.find((e) => e.state === 'active') ?? v.excerpts.find((e) => e.state === 'next');
}

/** The latest completed excerpt set, for a video's recap link. */
export function recapSetId(v: LibraryVideo): string | undefined {
	const doneIds = new Set(v.excerpts.filter((e) => e.state === 'done').map((e) => e.setId));
	// sets are newest first.
	return v.sets.find((s) => doneIds.has(s.setId))?.setId;
}

const recency = (v: LibraryVideo) => v.lastPracticedAt || v.createdAt;

/**
 * The Continue card's video: the most recently practised one with an
 * unfinished excerpt, else the most recent with a next-up excerpt, else none.
 */
export function featuredVideo(videos: LibraryVideo[]): LibraryVideo | undefined {
	const byRecency = videos
		.filter((v) => !v.processing)
		.sort((a, b) => recency(b).localeCompare(recency(a)));
	return (
		byRecency.find((v) => v.excerpts.some((e) => e.state === 'active')) ??
		byRecency.find((v) => v.excerpts.some((e) => e.state === 'next'))
	);
}

export type ExcerptLabel = { number: number; total: number };

/**
 * "Excerpt n of N" for every set in the library, keyed by set id. A set whose
 * range a later set superseded takes the number of the excerpt it overlaps.
 */
export function excerptLabels(videos: LibraryVideo[]): Record<string, ExcerptLabel> {
	const out: Record<string, ExcerptLabel> = {};
	for (const v of videos) {
		const total = v.excerpts.length;
		for (const s of v.sets) {
			const exact = v.excerpts.find((e) => e.setId === s.setId);
			const overlap =
				exact ?? v.excerpts.find((e) => e.tokenStart <= s.tokenEnd && s.tokenStart <= e.tokenEnd);
			if (overlap) out[s.setId] = { number: overlap.index, total };
		}
	}
	return out;
}

/** Words moved up by excerpts completed on or after `sinceDate` (YYYY-MM-DD in `timezone`). */
export function wordsMovedSince(videos: LibraryVideo[], sinceDate: string, timezone: string): number {
	const dayKey = new Intl.DateTimeFormat('en-CA', { timeZone: timezone });
	let words = 0;
	for (const v of videos) {
		for (const s of v.sets) {
			if (s.completedAt && dayKey.format(new Date(s.completedAt)) >= sinceDate) words += s.movesUp;
		}
	}
	return words;
}

/** "today" / "yesterday" / "3 days ago", or a short date past a week. */
export function formatPracticedAgo(iso: string, locale: string, now = new Date()): string {
	const then = new Date(iso);
	const startOf = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
	const days = Math.round((startOf(now) - startOf(then)) / 86_400_000);
	if (days < 7) return new Intl.RelativeTimeFormat(locale, { numeric: 'auto' }).format(-days, 'day');
	return new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric' }).format(then);
}
