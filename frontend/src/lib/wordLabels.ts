// Full-word labels for the Universal-Dependencies-style codes the analyzer
// emits on each Token (pos/tense/mood/person/number), resolved through
// paraglide's `m` messages so they render in the current interface
// language. Kept as separate maps per grammatical axis rather than one
// flat map because codes are not guaranteed unique across axes (e.g.
// "Imp" is both a tense and a mood).

import { m } from './paraglide/messages.js';
import type { LocalizedString } from './paraglide/runtime.js';

type MessageFn = () => LocalizedString;

const POS_LABELS: Record<string, MessageFn> = {
	ADJ: m.posAdj,
	ADP: m.posAdp,
	ADV: m.posAdv,
	AUX: m.posAux,
	CCONJ: m.posCconj,
	DET: m.posDet,
	INTJ: m.posIntj,
	NOUN: m.posNoun,
	NUM: m.posNum,
	PART: m.posPart,
	PRON: m.posPron,
	PROPN: m.posPropn,
	PUNCT: m.posPunct,
	SCONJ: m.posSconj,
	SYM: m.posSym,
	VERB: m.posVerb,
	X: m.posX
};

const TENSE_LABELS: Record<string, MessageFn> = {
	Pres: m.tensePres,
	Past: m.tensePast,
	Imp: m.tenseImp,
	Fut: m.tenseFut,
	Pqp: m.tensePqp
};

const MOOD_LABELS: Record<string, MessageFn> = {
	Ind: m.moodInd,
	Sub: m.moodSub,
	Imp: m.moodImp,
	Cnd: m.moodCnd
};

const PERSON_LABELS: Record<string, MessageFn> = {
	'1': m.personFirst,
	'2': m.personSecond,
	'3': m.personThird
};

const NUMBER_LABELS: Record<string, MessageFn> = {
	Sing: m.numberSing,
	Plur: m.numberPlur
};

function lookup(map: Record<string, MessageFn>, code: string): string {
	return map[code]?.() ?? code;
}

export const posLabel = (code: string): string => lookup(POS_LABELS, code);
export const tenseLabel = (code: string): string => lookup(TENSE_LABELS, code);
export const moodLabel = (code: string): string => lookup(MOOD_LABELS, code);
export const personLabel = (code: string): string => lookup(PERSON_LABELS, code);
export const numberLabel = (code: string): string => lookup(NUMBER_LABELS, code);

// user_words.status labels/underline treatment, shared by HoverToken (the
// reading-view underline) and the vocab dashboard (status badges/filters)
// -- see internal/review.MasteryTiers for where these tiers come from.
const STATUS_LABELS: Record<string, MessageFn> = {
	new: m.wordStatusNew,
	learning: m.wordStatusLearning,
	familiar: m.wordStatusFamiliar,
	strong: m.wordStatusStrong,
	known: m.wordStatusKnown,
	// Report-only category: no user_words row exists for this lemma.
	unknown: m.studyUnknownLabel
};

export const statusLabel = (status: string): string => lookup(STATUS_LABELS, status);

// Accent color for a saved word's tier, as a CSS custom-property name.
// Mostly reuses existing theme-safe vars so all three themes keep working;
// --tier-learning is the one purpose-built addition, because 'new' owns
// --sub-color and the study panel's coverage bar puts the two side by side.
// Distinct from the underline treatment below (a fading opacity on one
// color): a badge or pill needs to stay legible at rest, not fade toward
// invisible as mastery grows.
const STATUS_COLOR_VAR: Record<string, string> = {
	new: '--sub-color',
	learning: '--tier-learning',
	familiar: '--label-tense',
	strong: '--label-number',
	known: '--main-color',
	unknown: '--label-pos'
};

export const statusColorVar = (status: string | undefined): string =>
	(status !== undefined ? STATUS_COLOR_VAR[status] : undefined) ?? '--sub-color';

// Underline opacity (0-1) for a saved word's persistent reading-view
// mark, keyed on --sub-color -- fades out as mastery climbs rather than
// switching hue, so no new per-theme color variables are needed. 'new'
// and 'known' both render with no persistent mark: 'new' because nothing
// has been reviewed yet, 'known' because it no longer needs flagging.
const STATUS_UNDERLINE_OPACITY: Record<string, number> = {
	new: 1,
	learning: 0.8,
	familiar: 0.6,
	strong: 0.25,
	known: 0
};

export const statusUnderlineOpacity = (status: string | undefined): number =>
	status !== undefined ? (STATUS_UNDERLINE_OPACITY[status] ?? 0) : 0;
