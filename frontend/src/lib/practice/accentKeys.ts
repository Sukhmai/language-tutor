// Special-character sets and accent-form logic for the practice accent row.
// Pure so it can be unit-tested; AccentRow.svelte owns the DOM side.

const SETS: Record<string, string[]> = {
	es: ['á', 'é', 'í', 'ó', 'ú', 'ü', 'ñ', '¿', '¡'],
	fr: ['é', 'è', 'ê', 'ë', 'à', 'â', 'ç', 'î', 'ï', 'ô', 'ù', 'û', 'œ'],
	de: ['ä', 'ö', 'ü', 'ß', 'Ä', 'Ö', 'Ü'],
	it: ['à', 'è', 'é', 'ì', 'ò', 'ù']
};

/** The full special-character set for a language; empty when it has none (en). */
export function charSet(lang: string): string[] {
	return SETS[lang] ?? [];
}

const SPECIAL_BASE: Record<string, string> = { ß: 's', œ: 'o', '¿': '?', '¡': '!' };

export function baseOf(ch: string): string {
	return SPECIAL_BASE[ch] ?? ch.normalize('NFD')[0];
}

/**
 * The forms the character before the caret can take: the plain letter first,
 * then its accented forms, cased like `prev`. Null when it has no accented
 * form in this language's set (the row shows the full set instead).
 */
export function formsFor(prev: string, lang: string): string[] | null {
	if (!prev) return null;
	const lower = prev.toLowerCase();
	const b = baseOf(lower);
	const acc = charSet(lang)
		.filter((c) => c === c.toLowerCase())
		.filter((c) => baseOf(c) === b && c !== b);
	if (acc.length === 0) return null;
	const forms = [b, ...acc];
	return prev !== lower ? forms.map((f) => f.toUpperCase()) : forms;
}

export interface Edit {
	value: string;
	caret: number;
}

/** Insert `ch` over the selection [start, end); the caret lands after it. */
export function insertAt(value: string, start: number, end: number, ch: string): Edit {
	return { value: value.slice(0, start) + ch + value.slice(end), caret: start + ch.length };
}

/** Replace the character before `caret` with `ch`; the caret stays put. */
export function replacePrev(value: string, caret: number, ch: string): Edit {
	if (caret <= 0) return { value, caret };
	return { value: value.slice(0, caret - 1) + ch + value.slice(caret), caret: caret - 1 + ch.length };
}
