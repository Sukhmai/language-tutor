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
