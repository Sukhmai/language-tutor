// Pure aggregation behind the study panel's text report. Deliberately
// rune-free and Svelte-free: the numbers are worth unit-testing on their
// own, and keeping them out of a .svelte.ts module keeps the reactive
// surface in TextReport.svelte down to three $deriveds.
//
// Everything here works over a *set* of texts, not one. On `/` that set has
// exactly one member; on /chat/[id] and /submit it has one per analyzed
// assistant reply. Making the single-text case the N=1 case of the same
// code path is the whole reason the study registry exists.

import { ProcessingStepStatus, type ProcessingStep, type Token } from './gen/text/v1/text_pb';

/** One registered text's contribution to the report. */
export type StudySlot = {
	/** Unique per component instance -- NOT the text id; see studyReport.svelte.ts. */
	slotId: string;
	/** Registration order, stable across re-publishes. */
	seq: number;
	textId: string;
	tokens: Token[];
	/** The live map from TextProgress, mutated in place by HoverToken. */
	savedLemmas: Record<string, string>;
	steps: ProcessingStep[];
	analyzed: boolean;
};

// Bar/legend order: mastered mass on the left, the actionable slice on the
// right, so it sits adjacent to the chips rendered below it. `unknown` is
// deliberately separate from saved `new`: it means no user-word record.
export const MASTERY_TIERS = ['known', 'strong', 'familiar', 'learning', 'new', 'unknown'] as const;
export type MasteryTier = (typeof MASTERY_TIERS)[number];

/** Saved tiers that make a lemma show up in the "New here" chip list. */
const NEW_HERE_TIERS: readonly MasteryTier[] = ['new', 'learning'];

// L2 reading with hover glosses, not the usual 200-250wpm L1 figure.
const L2_WORDS_PER_MINUTE = 130;

const TIER_SET = new Set<string>(MASTERY_TIERS);

/** Canonical key shared by analyzer lemmas and saved-vocabulary maps. */
export function lemmaKey(lemma: string): string {
	return lemma.toLowerCase();
}

/**
 * A lemma's tier. Absent from the saved set means unknown/untracked: the
 * reader has not saved it yet. An unrecognized status fails closed to the
 * same category rather than silently forming a seventh tier or inflating
 * known coverage.
 */
function tierOf(status: string | undefined): MasteryTier {
	if (status === undefined) return 'unknown';
	return TIER_SET.has(status) ? (status as MasteryTier) : 'unknown';
}

/** Shared with TextProgress so "is this pipeline done" has one definition. */
export function isPipelineComplete(steps: ProcessingStep[]): boolean {
	return (
		steps.length > 0 &&
		steps.every(
			(step) =>
				step.status === ProcessingStepStatus.COMPLETE ||
				step.status === ProcessingStepStatus.SKIPPED
		)
	);
}

export type LemmaIndex = {
	/** Deduped across every text, in first-appearance order. */
	lemmas: string[];
	/** Total non-PUNCT tokens, i.e. running words. */
	occurrences: number;
	/** lemma -> frequencyRank at first sighting (0 means "not in the dictionary"). */
	firstRank: Map<string, number>;
};

/**
 * The lemma universe for a set of slots.
 *
 * Must NOT read slot.savedLemmas -- that is what keeps this out of the
 * save/unsave dependency graph, so clicking a word re-derives the cheap
 * coverage pass instead of re-walking every token in the thread.
 */
export function buildLemmaIndex(slots: StudySlot[]): LemmaIndex {
	const lemmas: string[] = [];
	const firstRank = new Map<string, number>();
	const seenTexts = new Set<string>();
	let occurrences = 0;

	for (const slot of slots) {
		// An unanalyzed slot has no tokens; including it would make the
		// counts jump as replies land. Its contribution is the processing
		// row, not the numbers.
		if (!slot.analyzed) continue;
		// The same text can legitimately be mounted twice (two replies with
		// identical content). Count it once so occurrences stay honest.
		if (seenTexts.has(slot.textId)) continue;
		seenTexts.add(slot.textId);

		for (const token of slot.tokens) {
			// Same predicate the server uses to build the saved-lemma query
			// (+page.server.ts, server/textProgress.ts). If these drift, the
			// panel's denominators stop matching the underlines.
			const lemma = lemmaKey(token.lemma);
			if (token.pos === 'PUNCT' || lemma === '') continue;
			occurrences += 1;
			// Saved vocabulary is keyed lower-case by the backend, so normalize
			// here as well (important for sentence-initial/proper-case tokens).
			if (!firstRank.has(lemma)) {
				firstRank.set(lemma, token.frequencyRank);
				lemmas.push(lemma);
			}
		}
	}

	return { lemmas, occurrences, firstRank };
}

/**
 * One saved-lemma map for the whole thread. Present keys overwrite, absent
 * keys never delete -- so a save stays visible even if another slot's map
 * hasn't caught up. Reading each slot's map here is what subscribes the
 * report to HoverToken's in-place mutations.
 */
export function mergeSavedLemmas(slots: StudySlot[]): Record<string, string> {
	const merged: Record<string, string> = {};
	for (const slot of [...slots].sort((a, b) => a.seq - b.seq)) {
		for (const rawLemma of Object.keys(slot.savedLemmas)) {
			merged[lemmaKey(rawLemma)] = slot.savedLemmas[rawLemma];
		}
	}
	return merged;
}

export type Coverage = {
	/** Unique lemmas -- the denominator for every percentage here. */
	total: number;
	counts: Record<MasteryTier, number>;
	/** 0-1. Share of this text's vocabulary with a saved known-tier status. */
	knownShare: number;
};

/**
 * Coverage by mastery tier, counted over unique lemmas rather than running
 * words. Types, not tokens, because everything else in the panel is
 * lemma-shaped (the chips, the unique count, the saved set) and one
 * denominator keeps the headline, the bar and the chip count mutually
 * consistent. Occurrence-weighting would let de/la/que pin the headline near
 * 100% no matter what you were reading.
 */
export function buildCoverage(index: LemmaIndex, merged: Record<string, string>): Coverage {
	const counts: Record<MasteryTier, number> = {
		known: 0,
		strong: 0,
		familiar: 0,
		learning: 0,
		new: 0,
		unknown: 0
	};

	for (const lemma of index.lemmas) {
		counts[tierOf(merged[lemma])] += 1;
	}

	const total = index.lemmas.length;
	// Unsaved words are not evidence of knowledge, even though they are not in
	// the saved vocabulary. Keep them out of the known percentage.
	const notKnown = counts.new + counts.learning + counts.unknown;

	return { total, counts, knownShare: total === 0 ? 0 : (total - notKnown) / total };
}

function sortByFrequency(index: LemmaIndex, lemmas: string[]): string[] {
	return [...lemmas]
		.sort((a, b) => {
			const rankA = index.firstRank.get(a) ?? 0;
			const rankB = index.firstRank.get(b) ?? 0;
			if (rankA === rankB) return 0;
			if (rankA === 0) return 1;
			if (rankB === 0) return -1;
			return rankA - rankB;
		});
}

/** Numeric forms are not useful vocabulary suggestions in the study panel. */
function isNumericLemma(lemma: string): boolean {
	return /^\p{Number}+$/u.test(lemma);
}

function studyChipLemmas(index: LemmaIndex, predicate: (lemma: string) => boolean): string[] {
	return sortByFrequency(
		index,
		index.lemmas.filter((lemma) => !isNumericLemma(lemma) && predicate(lemma))
	);
}

/** Saved new/learning lemmas worth showing as chips, most frequent first. */
export function newHereLemmas(index: LemmaIndex, merged: Record<string, string>): string[] {
	return studyChipLemmas(index, (lemma) => NEW_HERE_TIERS.includes(tierOf(merged[lemma])));
}

/** Unsaved lemmas, kept separate from words explicitly saved as "new". */
export function unknownLemmas(index: LemmaIndex, merged: Record<string, string>): string[] {
	return studyChipLemmas(index, (lemma) => tierOf(merged[lemma]) === 'unknown');
}

export function readTimeMinutes(occurrences: number): number {
	if (occurrences === 0) return 0;
	return Math.max(1, Math.ceil(occurrences / L2_WORDS_PER_MINUTE));
}
