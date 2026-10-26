import { CheckResult } from '../gen/vocab/v1/vocab_pb';

// Shared answer matching for video practice. The comparison cases mirror
// backend/internal/review/testdata/compare_cases.json.

const ACCENTS: Record<string, string> = { á: 'a', é: 'e', í: 'i', ó: 'o', ú: 'u', ü: 'u' };

// ñ is deliberately left alone: it is a distinct letter, not an accented n.
function normalize(s: string): string {
	return s.toLowerCase().replace(/[áéíóúü]/g, (c) => ACCENTS[c]);
}

function isAdjacentTransposition(a: string, b: string): boolean {
	const ra = Array.from(a);
	const rb = Array.from(b);
	if (ra.length !== rb.length) return false;

	const first = ra.findIndex((r, i) => r !== rb[i]);
	if (first < 0 || first + 1 >= ra.length) return false;
	if (ra[first] !== rb[first + 1] || ra[first + 1] !== rb[first]) return false;
	return ra.slice(first + 2).join('') === rb.slice(first + 2).join('');
}

/** review.Compare: exact, accent/case-only or one adjacent swap (close), else incorrect. */
export function compare(typed: string, correct: string): CheckResult {
	if (typed === correct) return CheckResult.EXACT;
	const nt = normalize(typed);
	const nc = normalize(correct);
	if (nt === nc || isAdjacentTransposition(nt, nc)) return CheckResult.CLOSE;
	return CheckResult.INCORRECT;
}

/** review.AccentSlip: only accents/diaeresis differ (case aside). Accepted at reduced credit. */
export function isAccentSlip(typed: string, correct: string): boolean {
	return typed.toLowerCase() !== correct.toLowerCase() && normalize(typed) === normalize(correct);
}

/** A line split for display: words keep their index, punctuation and spaces don't. */
export type LineSegment = { text: string; word: number | null };
export type LineSide = { segments: LineSegment[]; ok: boolean[] };

function splitLine(s: string): { words: string[]; segments: LineSegment[] } {
	const words: string[] = [];
	const segments: LineSegment[] = [];
	let last = 0;
	for (const match of s.matchAll(/[\p{L}\p{N}]+/gu)) {
		const at = match.index ?? 0;
		if (at > last) segments.push({ text: s.slice(last, at), word: null });
		segments.push({ text: match[0], word: words.length });
		words.push(match[0]);
		last = at + match[0].length;
	}
	if (last < s.length) segments.push({ text: s.slice(last), word: null });
	return { words, segments };
}

// The shortest transcript word that tolerates a one-letter slip.
const MIN_FUZZY_WORD_LENGTH = 5;

function withinOneEdit(a: string[], b: string[]): boolean {
	if (a.length < b.length) [a, b] = [b, a];
	if (a.length - b.length > 1) return false;
	let i = 0;
	while (i < b.length && a[i] === b[i]) i++;
	if (i === b.length) return true;
	// Same length: substitution at i. One longer: a has an extra rune at i.
	return a.slice(i + 1).join('') === b.slice(a.length === b.length ? i + 1 : i).join('');
}

/** review.lineWordMatches: numerals match anything, Compare slips pass, and longer words pass within one edit. */
function lineWordMatches(typed: string, correct: string): boolean {
	if (/\p{N}/u.test(correct) || compare(typed, correct) !== CheckResult.INCORRECT) return true;
	const nc = Array.from(normalize(correct));
	return nc.length >= MIN_FUZZY_WORD_LENGTH && withinOneEdit(Array.from(normalize(typed)), nc);
}

/**
 * How one transcript word fared. hit: typed as is (capitalisation ignored).
 * near: accepted, but with an accent slip or a one-letter typo. wrong: a
 * different word was typed in its place. miss: nothing typed for it.
 */
export type LineWordStatus = 'hit' | 'near' | 'wrong' | 'miss';
export type LineWordResult = { status: LineWordStatus; typed?: string };

/**
 * review.CompareLine, plus the alignment behind it: which transcript words
 * were heard (ok) and which typed words were right. Extra typed words before
 * the first or after the last transcript word are free: the playback window
 * is padded and can bleed in a neighbouring line's words. Shares
 * backend/internal/review/testdata/line_cases.json with the Go tests.
 */
export function alignLine(
	typed: string,
	correct: string
): { errors: number; correct: LineSide; typed: LineSide; words: LineWordResult[]; extras: string[] } {
	const t = splitLine(typed);
	const c = splitLine(correct);
	const matches = (i: number, j: number) => lineWordMatches(t.words[j], c.words[i]);
	// Cost of an extra typed word once i transcript words are consumed.
	const insertCost = (i: number) => (i === 0 || i === c.words.length ? 0 : 1);

	const dist = Array.from({ length: c.words.length + 1 }, (_, i) =>
		Array.from({ length: t.words.length + 1 }, (_, j) => (j === 0 ? i : 0))
	);
	for (let i = 1; i <= c.words.length; i++) {
		for (let j = 1; j <= t.words.length; j++) {
			const substitution = dist[i - 1][j - 1] + (matches(i - 1, j - 1) ? 0 : 1);
			dist[i][j] = Math.min(substitution, dist[i - 1][j] + 1, dist[i][j - 1] + insertCost(i));
		}
	}

	const correctOk = c.words.map(() => false);
	const typedOk = t.words.map(() => false);
	const words: LineWordResult[] = c.words.map(() => ({ status: 'miss' }));
	const extras: string[] = [];
	let i = c.words.length;
	let j = t.words.length;
	while (i > 0 || j > 0) {
		if (i > 0 && j > 0 && dist[i][j] === dist[i - 1][j - 1] && matches(i - 1, j - 1)) {
			correctOk[i - 1] = true;
			typedOk[j - 1] = true;
			const typedWord = t.words[j - 1];
			words[i - 1] =
				typedWord.toLowerCase() === c.words[i - 1].toLowerCase()
					? { status: 'hit' }
					: { status: 'near', typed: typedWord };
			i--;
			j--;
		} else if (j > 0 && dist[i][j] === dist[i][j - 1] + insertCost(i)) {
			// Prefer a stray typed word over a miss or substitution on a cost tie, so the
			// neighbouring words that did match keep their hit.
			if (insertCost(i) > 0) extras.unshift(t.words[j - 1]);
			j--;
		} else if (i > 0 && dist[i][j] === dist[i - 1][j] + 1) {
			i--;
		} else if (i > 0 && j > 0 && dist[i][j] === dist[i - 1][j - 1] + 1) {
			words[i - 1] = { status: 'wrong', typed: t.words[j - 1] };
			i--;
			j--;
		} else {
			// Extras before the first or after the last transcript word are free.
			if (insertCost(i) > 0) extras.unshift(t.words[j - 1]);
			j--;
		}
	}

	return {
		errors: dist[c.words.length][t.words.length],
		correct: { segments: c.segments, ok: correctOk },
		typed: { segments: t.segments, ok: typedOk },
		words,
		extras
	};
}

// --- Whole-answer grading ---------------------------------------------------
// Ports of review.MatchesGloss and review.LineAccepted, so a typed answer is
// graded on the spot; the server grades it again when recording the attempt.

/** review.GlossAnswers: each ,/; item of a gloss, the whole gloss, "to" optional, qualifiers dropped. */
function glossAnswers(gloss: string): string[] {
	const seen = new Set<string>();
	const out: string[] = [];
	const add = (raw: string) => {
		const s = raw.split(/\s+/).filter(Boolean).join(' ').toLowerCase();
		if (s === '') return;
		for (const v of [s, s.startsWith('to ') ? s.slice(3) : s]) {
			if (v !== '' && !seen.has(v)) {
				seen.add(v);
				out.push(v);
			}
		}
	};

	let item = '';
	let bare = '';
	let depth = 0;
	for (const ch of gloss) {
		if (ch === '(') depth++;
		else if (ch === ')') {
			if (depth > 0) depth--;
		} else if (depth > 0) continue;
		else if (ch === ',' || ch === ';') {
			add(item);
			item = '';
			bare += ch;
		} else {
			item += ch;
			bare += ch;
		}
	}
	add(item);
	add(bare);
	return out;
}

const SUBJECT_PRONOUNS = ['i ', 'you ', 'he ', 'she ', 'it ', 'we ', 'they ', 'to '];

/** review.englishBases: dictionary-form candidates of an English answer. Over-generating only widens what is accepted. */
function englishBases(s: string): string[] {
	const forms = [s];
	for (const p of SUBJECT_PRONOUNS) {
		if (s.startsWith(p) && s.length > p.length) forms.push(s.slice(p.length));
	}
	const out = [...forms];
	for (const f of forms) {
		if (f.endsWith('ies') && f.length > 4) out.push(f.slice(0, -3) + 'y');
		else if (f.endsWith('es') && f.length > 3) out.push(f.slice(0, -2), f.slice(0, -1));
		else if (f.endsWith('s') && !f.endsWith('ss') && f.length > 3) out.push(f.slice(0, -1));
		if (f.endsWith('ing') && f.length > 5) out.push(f.slice(0, -3), f.slice(0, -3) + 'e');
		if (f.endsWith('ed') && f.length > 4) out.push(f.slice(0, -2), f.slice(0, -2) + 'e');
	}
	return out;
}

/** review.typedItems: ,/; separated senses of a typed answer, qualifiers and edge punctuation dropped. */
function typedItems(answer: string): string[] {
	const items: string[] = [];
	let item = '';
	let depth = 0;
	const flush = () => {
		const s = item
			.replace(/^[.,!?¡¿:]+|[.,!?¡¿:]+$/g, '')
			.split(/\s+/)
			.filter(Boolean)
			.join(' ')
			.toLowerCase();
		if (s !== '') items.push(s);
		item = '';
	};
	for (const ch of answer) {
		if (ch === '(') depth++;
		else if (ch === ')') {
			if (depth > 0) depth--;
		} else if (depth > 0) continue;
		else if (ch === ',' || ch === ';') flush();
		else item += ch;
	}
	flush();
	return items;
}

/** review.MatchesGloss: every sense listed in the answer must be accepted for the gloss. */
export function matchesGloss(answer: string, gloss: string): boolean {
	const accepted = new Set(glossAnswers(gloss));
	for (const a of [...accepted]) for (const b of englishBases(a)) accepted.add(b);
	const items = typedItems(answer);
	return items.length > 0 && items.every((item) => englishBases(item).some((b) => accepted.has(b)));
}

/** review.LineAccepted: exact word-for-word below four words, then one slip per four words. */
export function lineAccepted(typed: string, correct: string): boolean {
	const { errors, correct: line } = alignLine(typed, correct);
	const words = line.segments.filter((s) => s.word !== null).length;
	return errors <= Math.floor(words / 4);
}

export type GradableAnswer = { translation?: string; alternatives?: string; text?: string; correct?: string };

/**
 * The verdict the server's SubmitAnswer would reach for the item kinds it
 * grades from the stored answer, or null for kinds it grades by other means
 * (shadow, use) or when the answer isn't loaded.
 */
export function gradeLocally(kind: string, typed: string, answer: GradableAnswer | null): boolean | null {
	if (!answer) return null;
	switch (kind) {
		case 'meaning':
			if (answer.translation === undefined) return null;
			return [answer.translation, ...(answer.alternatives ?? '').split('|')].some(
				(gloss) => gloss !== '' && matchesGloss(typed, gloss)
			);
		case 'dictation':
			return answer.text === undefined ? null : lineAccepted(typed, answer.text);
		case 'comprehension':
		case 'recognition':
			return answer.correct === undefined ? null : typed === answer.correct;
		case 'cloze':
			return answer.text === undefined ? null : compare(typed, answer.text) !== CheckResult.INCORRECT;
		default:
			return null;
	}
}
