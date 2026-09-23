import { CheckResult, ReviewMode, type ReviewCard } from '../gen/vocab/v1/vocab_pb';

// A port of backend/internal/review/answer.go, so the practice runner can
// show a verdict the moment an answer is in instead of after SubmitAnswer's
// round trip. The server still grades and records authoritatively; both
// implementations run the same cases (backend/internal/review/testdata/
// compare_cases.json), so change them together.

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

/** review.MatchesTranslation, without alts (SubmitAnswer passes none). */
export function matchesTranslation(selected: string, correct: string): boolean {
	return selected.trim().toLowerCase() === correct.trim().toLowerCase();
}

/**
 * The verdict SubmitAnswer will reach for this card, or null when only the
 * server can decide: cards without a shipped answer (persisted before the
 * field existed), and typed-recognition misses, which the server re-checks
 * against dictionary alternatives it alone can look up.
 */
export function gradeLocally(
	card: Pick<ReviewCard, 'mode' | 'answer'>,
	answer: string
): CheckResult | null {
	if (card.answer === '') return null;
	switch (card.mode) {
		case ReviewMode.RECOGNITION:
			return matchesTranslation(answer, card.answer) ? CheckResult.EXACT : CheckResult.INCORRECT;
		case ReviewMode.RECALL:
			return compare(answer, card.answer);
		case ReviewMode.TYPED_RECOGNITION: {
			const result = compare(answer, card.answer);
			if (result === CheckResult.INCORRECT && answer.trim() !== '') return null;
			return result;
		}
		default:
			return null;
	}
}
