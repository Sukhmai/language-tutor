import { m } from '$lib/paraglide/messages.js';
import type { SetSummary } from '$lib/gen/practice/v1/practice_pb';
import type { ArcItem } from '$lib/SessionArc.svelte';

// A video set as the practice rail shows it. Plain data so it survives a
// form-action round trip (loadMoreSets).
export type VideoRailSet = {
	setId: string;
	status: string;
	createdAt: string;
	completedAt: string;
	title: string;
	textId: string;
	// Excerpt start in the video, or -1 for a set without audio timings.
	startMillis: number;
	movesUp: number;
	movesDown: number;
	correct: number;
	graded: number;
	items: ArcItem[];
};

export function toVideoRailSet(s: SetSummary): VideoRailSet {
	return {
		setId: s.setId,
		status: s.status,
		createdAt: s.createdAt,
		completedAt: s.completedAt,
		title: s.title,
		textId: s.textId,
		startMillis: s.hasAudio ? s.startMillis : -1,
		movesUp: s.movesUp,
		movesDown: s.movesDown,
		correct: s.correctCount,
		graded: s.gradedCount,
		items: s.items.map((i) => ({ section: i.section, completed: i.outcome !== '', outcome: i.outcome }))
	};
}

// An active set resumes in the runner; anything else opens its recap.
export function videoSetHref(set: { setId: string; status: string }): string {
	return set.status === 'active'
		? `/practice/video/${set.setId}`
		: `/practice/video/${set.setId}/recap`;
}

// The runner renders bare; everything else under /practice (the recap
// included) sits in the three-column shell.
export function isVideoRunnerPath(pathname: string): boolean {
	return /^\/practice\/video\/[^/]+\/?$/.test(pathname);
}

// Full-screen practice takeovers that skip the three-column shell: the video
// runner and Word Storm.
export function isBarePracticePath(pathname: string): boolean {
	return isVideoRunnerPath(pathname) || /^\/practice\/storm\/?$/.test(pathname);
}

// The section shape of a standard ten-item video set (videopractice.Plan),
// for previewing an excerpt that has no set yet.
export const VIDEO_SET_SHAPE: ArcItem[] = [
	...Array.from({ length: 2 }, () => ({ section: 'warmup' })),
	...Array.from({ length: 6 }, () => ({ section: 'focus' })),
	{ section: 'production' },
	{ section: 'transfer' }
];

const KIND_LABELS: Record<string, () => string> = {
	shadow: m.practiceVideoSectionShadow,
	dictation: m.practiceVideoSectionDictation,
	comprehension: m.practiceVideoSectionComprehension,
	meaning: m.practiceVideoSectionMeaning,
	use: m.practiceSectionProduction,
	cloze: m.practiceVideoSectionCloze,
	recognition: m.practiceVideoSectionRecognition
};

export function videoKindLabel(kind: string): string {
	return KIND_LABELS[kind]?.() ?? kind;
}
