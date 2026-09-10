// Pure aggregation behind the study panel's text report. Deliberately
// rune-free and Svelte-free: the numbers are worth unit-testing on their
// own, and keeping them out of a .svelte.ts module keeps the reactive
// surface in TextReport.svelte down to a handful of $deriveds.
//
// Everything here works over a *set* of texts, not one. On the reading route
// that set normally has exactly one member. Making the single-text case the
// N=1 case of the same code path is the whole reason the study registry exists.

import {
	ProcessingStepStatus,
	type ProcessingStep,
	type SentenceTranslation,
	type Token
} from './gen/text/v1/text_pb';

/** One registered text's contribution to the report. */
export type StudySlot = {
	/** Unique per component instance -- NOT the text id; see studyReport.svelte.ts. */
	slotId: string;
	/** Registration order, stable across re-publishes. */
	seq: number;
	textId: string;
	tokens: Token[];
	/** The live sense-status map from TextProgress, mutated by HoverToken. */
	savedSenses: Record<string, string>;
	/** Sentence-scoped natural translations, for the mobile phrase card in the
	    study sheet (the desktop SelectionRibbon gets them straight from
	    TextProgress). Empty until the translate pass has run. */
	sentenceTranslations: SentenceTranslation[];
	steps: ProcessingStep[];
	analyzed: boolean;
};

// Bar/legend order: mastered mass on the left, the actionable slice on the
// right, so it sits adjacent to the chips rendered below it. `unknown` is
// deliberately separate from saved `new`: it means no user-word record.
export const MASTERY_TIERS = ['known', 'strong', 'familiar', 'learning', 'new', 'unknown'] as const;
export type MasteryTier = (typeof MASTERY_TIERS)[number];

// L2 reading with hover glosses, not the usual 200-250wpm L1 figure.
const L2_WORDS_PER_MINUTE = 130;

const TIER_SET = new Set<string>(MASTERY_TIERS);

/** Canonical display normalization for an unresolved fallback key. */
export function lemmaKey(lemma: string): string {
	return lemma.toLowerCase();
}

/**
 * The key shared by a rendered occurrence and the saved-vocabulary map.
 *
 * The lexeme -- lemma + POS -- is the vocabulary unit, so every sense of a
 * word matches the one saved entry for it. Keying this on the sense instead
 * made an alternate meaning of a known word ("hora" met as "time" when it was
 * saved as "hour") render as unsaved, which is both wrong and, to a reader,
 * baffling. Which sense an occurrence carried is still recorded server-side
 * per encounter; it is just not identity.
 *
 * A token the dictionary has no entry for at all still receives a stable
 * local key so it remains a distinct unknown item in reports.
 */
export function vocabularyKey(token: Token): string {
	if (token.lexemeId !== '') return token.lexemeId;
	return `unresolved:${lemmaKey(token.lemma)}:${token.pos}`;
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

export type LexemeIndex = {
	/** Deduped senses across every text, in first-appearance order. */
	keys: string[];
	/** Total non-PUNCT tokens, i.e. running words. */
	occurrences: number;
	/** sense key -> frequency rank at first sighting (0 means unranked). */
	firstRank: Map<string, number>;
	/** sense key -> learner-facing lemma label at first sighting. */
	labels: Map<string, string>;
	/** sense key -> part of speech at first sighting, used by preset scoring. */
	pos: Map<string, string>;
	/** sense key -> occurrences in report order, used by the chip's find cycle. */
	occurrenceLocations: Map<string, TokenLocation[]>;
};

export type TokenLocation = {
	textId: string;
	tokenPosition: number;
};

export type StudyChip = {
	key: string;
	lemma: string;
	count: number;
	/** Frequency rank at first sighting; 0 means the lemma is unranked. */
	rank: number;
	/** Part of speech at first sighting. */
	pos: string;
	locations: TokenLocation[];
};

/** A source-aware DOM id so identical token positions across passages do not collide. */
export function tokenAnchorId(textId: string, tokenPosition: number): string {
	return `token-${textId}-${tokenPosition}`;
}

/**
 * The lemma universe for a set of slots.
 *
 * Must NOT read slot.savedSenses -- that is what keeps this out of the
 * save/unsave dependency graph, so clicking a word re-derives the cheap
 * coverage pass instead of re-walking every token in the thread.
 */
export function buildLexemeIndex(slots: StudySlot[]): LexemeIndex {
	const keys: string[] = [];
	const firstRank = new Map<string, number>();
	const labels = new Map<string, string>();
	const pos = new Map<string, string>();
	const occurrenceLocations = new Map<string, TokenLocation[]>();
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
			if (token.pos === 'PUNCT' || token.lemma === '') continue;
			occurrences += 1;
			const key = vocabularyKey(token);
			const locations = occurrenceLocations.get(key);
			if (locations) locations.push({ textId: slot.textId, tokenPosition: token.position });
			else occurrenceLocations.set(key, [{ textId: slot.textId, tokenPosition: token.position }]);
			if (!firstRank.has(key)) {
				firstRank.set(key, token.frequencyRank);
				labels.set(key, lemmaKey(token.lemma));
				pos.set(key, token.pos);
				keys.push(key);
			}
		}
	}

	return { keys, occurrences, firstRank, labels, pos, occurrenceLocations };
}

/**
 * One saved-lemma map for the whole thread. Present keys overwrite, absent
 * keys never delete -- so a save stays visible even if another slot's map
 * hasn't caught up. Reading each slot's map here is what subscribes the
 * report to HoverToken's in-place mutations.
 */
export function mergeSavedSenses(slots: StudySlot[]): Record<string, string> {
	const merged: Record<string, string> = {};
	for (const slot of [...slots].sort((a, b) => a.seq - b.seq)) {
		for (const key of Object.keys(slot.savedSenses)) {
			merged[key] = slot.savedSenses[key];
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
export function buildCoverage(index: LexemeIndex, merged: Record<string, string>): Coverage {
	const counts: Record<MasteryTier, number> = {
		known: 0,
		strong: 0,
		familiar: 0,
		learning: 0,
		new: 0,
		unknown: 0
	};

	for (const key of index.keys) {
		counts[tierOf(merged[key])] += 1;
	}

	const total = index.keys.length;
	// Learning words count as known coverage; only explicitly new and unsaved
	// words remain outside the known percentage.
	const notKnown = counts.new + counts.unknown;

	return { total, counts, knownShare: total === 0 ? 0 : (total - notKnown) / total };
}

function sortByFrequency(index: LexemeIndex, keys: string[]): string[] {
	return [...keys]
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

function studyChips(index: LexemeIndex, predicate: (key: string) => boolean): StudyChip[] {
	return sortByFrequency(index, index.keys.filter((key) => predicate(key)))
		.filter((key) => !isNumericLemma(index.labels.get(key) ?? ''))
		.map((key) => {
			const locations = index.occurrenceLocations.get(key) ?? [];
			if (locations.length === 0) return null;
			return {
				key,
				lemma: index.labels.get(key) ?? '',
				count: locations.length,
				rank: index.firstRank.get(key) ?? 0,
				pos: index.pos.get(key) ?? '',
				locations
			};
		})
		.filter((chip): chip is StudyChip => chip !== null);
}

/** Unsaved senses, kept separate from words explicitly saved as "new". */
export function unknownLexemes(index: LexemeIndex, merged: Record<string, string>): StudyChip[] {
	return studyChips(index, (key) => tierOf(merged[key]) === 'unknown');
}

// ---------------------------------------------------------------------------
// Add pool
// ---------------------------------------------------------------------------

/**
 * The pool presets. These are *targets*, not guarantees: a short text may not
 * have 22 unknown words worth suggesting, in which case the preset yields
 * fewer. See selectPreset.
 */
export const POOL_PRESETS = [
	{ id: 'light', target: 5 },
	{ id: 'steady', target: 10 },
	{ id: 'deep', target: 22 }
] as const;

export type PoolPresetId = (typeof POOL_PRESETS)[number]['id'];

/** The preset a fresh pool loads with. */
export const DEFAULT_PRESET: PoolPresetId = 'steady';

// Scoring weights. Exported because they are the tuning surface: the ranking
// is a judgement call about what "worth studying" means, not a fact. They
// share the frequency half of the score, so they sum to 1.
export const W_COUNT = 0.55;
export const W_RANK = 0.45;

// The lemma-frequency table is seeded from hermitdave's es_50k list (see
// analyzer/scripts/build_frequency_dict.py), so 50k is the practical floor of
// usefulness -- a rank at or past it carries no signal.
const MAX_LEMMA_RANK = 50_000;

// Content words are what a reader gains from studying; function words are
// acquired by exposure and clutter a hand-curated pool. PROPN sits low
// because names are text-specific and rarely met again.
const POS_WEIGHTS: Record<string, number> = {
	NOUN: 1,
	VERB: 1,
	ADJ: 1,
	ADV: 0.7,
	PROPN: 0.3,
	PRON: 0.2,
	DET: 0.2,
	ADP: 0.2,
	AUX: 0.2,
	CCONJ: 0.2,
	SCONJ: 0.2,
	PART: 0.2,
	INTJ: 0.2
};

function posWeight(pos: string): number {
	return POS_WEIGHTS[pos] ?? 0.5;
}

/**
 * How much of this text this word accounts for, on 0-1.
 *
 * Log rather than a plain count/maxCount ratio because one function word
 * repeated forty times would otherwise pin itself at 1.0 and squash every
 * content word in the text into the bottom tenth of the scale, which is
 * precisely the distribution real prose has.
 */
function countWeight(count: number, maxCount: number): number {
	if (maxCount <= 0 || count <= 0) return 0;
	if (maxCount === 1) return 1;
	return Math.log1p(count) / Math.log1p(maxCount);
}

/**
 * Rarity, on 0-1, where 1 is the most common word in the language.
 *
 * Log rather than linear because frequency ranks are Zipfian: the gap between
 * rank 50 and 500 matters far more to a learner than the gap between 20,000
 * and 20,450. An unranked lemma (rank 0) scores 0 -- it is either a proper
 * noun or something the dictionary has never seen, and neither is a
 * confident recommendation.
 */
function inverseRank(rank: number): number {
	if (rank <= 0) return 0;
	if (rank >= MAX_LEMMA_RANK) return 0;
	return Math.min(1, Math.max(0, 1 - Math.log(rank) / Math.log(MAX_LEMMA_RANK)));
}

/**
 * How much studying this word is likely to pay off in this text.
 *
 * Part of speech scales the frequency signals rather than being added
 * alongside them. As a fourth summand it could only ever shift a word by its
 * own weight, which a preposition's enormous occurrence count swamps -- a
 * cold-start reader's pool came out as "de, que, ...". Multiplying says the
 * right thing instead: POS is how much a word of this kind is worth studying
 * at all, and the frequency terms are how much of that value is on offer here.
 *
 * NOTE: the design calls for one more term, a cognate penalty -- a Spanish
 * word an English reader can already guess ("importante") is a poor use of a
 * review slot. There is no cognate signal anywhere in the backend today, so
 * that term is deliberately absent rather than faked; add it here when one
 * lands.
 */
export function scoreChip(chip: StudyChip, maxCount: number): number {
	const frequency =
		W_COUNT * countWeight(chip.count, maxCount) + W_RANK * inverseRank(chip.rank);
	return posWeight(chip.pos) * frequency;
}

/**
 * The `target` best-value chips, as vocabulary keys.
 *
 * Ties break on the incoming (frequency) order, so the selection is stable
 * across re-derivations -- the pool must not reshuffle itself underneath a
 * reader who is editing it.
 */
export function selectPreset(chips: StudyChip[], target: number): string[] {
	if (target <= 0) return [];

	const eligible = chips.filter((chip) => chip.count > 0);
	if (eligible.length === 0) return [];

	const maxCount = eligible.reduce((max, chip) => Math.max(max, chip.count), 0);
	const scores = new Map(eligible.map((chip) => [chip.key, scoreChip(chip, maxCount)]));
	const order = new Map(eligible.map((chip, position) => [chip.key, position]));

	return [...eligible]
		.sort((a, b) => {
			const delta = (scores.get(b.key) ?? 0) - (scores.get(a.key) ?? 0);
			if (delta !== 0) return delta;
			return (order.get(a.key) ?? 0) - (order.get(b.key) ?? 0);
		})
		.slice(0, target)
		.map((chip) => chip.key);
}

// A new word does not cost one review a day forever -- SRS intervals stretch,
// so the steady-state daily load per added word is well under 1. This is the
// figure behind "+6 cards a day" for a ten-word pool.
export const CARDS_PER_NEW_WORD = 0.6;

/** Share of this text's vocabulary the pool would move out of "unknown". 0-1. */
export function poolCoverageGain(poolSize: number, total: number): number {
	if (total === 0) return 0;
	return poolSize / total;
}

/** Rough added daily review load, for the pool's rationale line. */
export function poolCardLoad(poolSize: number): number {
	return Math.round(poolSize * CARDS_PER_NEW_WORD);
}

export function readTimeMinutes(occurrences: number): number {
	if (occurrences === 0) return 0;
	return Math.max(1, Math.ceil(occurrences / L2_WORDS_PER_MINUTE));
}
