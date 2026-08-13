// Full-word labels for the Universal-Dependencies-style codes the analyzer
// emits on each Token (pos/tense/mood/person/number). Kept as separate maps
// per grammatical axis rather than one flat map because codes are not
// guaranteed unique across axes (e.g. "Imp" is both a tense and a mood).

export const POS_LABELS: Record<string, string> = {
	ADJ: 'Adjective',
	ADP: 'Preposition',
	ADV: 'Adverb',
	AUX: 'Auxiliary Verb',
	CCONJ: 'Coordinating Conjunction',
	DET: 'Determiner',
	INTJ: 'Interjection',
	NOUN: 'Noun',
	NUM: 'Numeral',
	PART: 'Particle',
	PRON: 'Pronoun',
	PROPN: 'Proper Noun',
	PUNCT: 'Punctuation',
	SCONJ: 'Subordinating Conjunction',
	SYM: 'Symbol',
	VERB: 'Verb',
	X: 'Other'
};

export const TENSE_LABELS: Record<string, string> = {
	Pres: 'Present',
	Past: 'Past',
	Imp: 'Imperfect',
	Fut: 'Future',
	Pqp: 'Pluperfect'
};

export const MOOD_LABELS: Record<string, string> = {
	Ind: 'Indicative',
	Sub: 'Subjunctive',
	Imp: 'Imperative',
	Cnd: 'Conditional'
};

export const PERSON_LABELS: Record<string, string> = {
	'1': 'First Person',
	'2': 'Second Person',
	'3': 'Third Person'
};

export const NUMBER_LABELS: Record<string, string> = {
	Sing: 'Singular',
	Plur: 'Plural'
};

function lookup(map: Record<string, string>, code: string): string {
	return map[code] ?? code;
}

export const posLabel = (code: string): string => lookup(POS_LABELS, code);
export const tenseLabel = (code: string): string => lookup(TENSE_LABELS, code);
export const moodLabel = (code: string): string => lookup(MOOD_LABELS, code);
export const personLabel = (code: string): string => lookup(PERSON_LABELS, code);
export const numberLabel = (code: string): string => lookup(NUMBER_LABELS, code);
