// Word-level video sync: which transcript token is being spoken right now.
//
// Rule is "last word that started", not start <= t < end: ~13% of words are
// followed by a pause, and a strict window would blink the highlight off in
// each one. A word stays lit until the next starts, but only up to
// HOLD_AFTER_END_MS past its own end, so silence/music does not leave a stale
// word lit.

export type TokenTiming = { startMillis: number; endMillis: number };

export type WordIndex = {
	starts: number[];
	ends: number[];
	positions: number[];
};

const HOLD_AFTER_END_MS = 600;

export function buildWordIndex(timings: Map<number, TokenTiming> | null): WordIndex {
	const rows = [...(timings ?? [])].sort(
		([pa, a], [pb, b]) => a.startMillis - b.startMillis || pa - pb
	);
	return {
		starts: rows.map(([, t]) => t.startMillis),
		ends: rows.map(([, t]) => t.endMillis),
		positions: rows.map(([p]) => p)
	};
}

export function speakingPosition(index: WordIndex, millis: number): number | null {
	let lo = 0;
	let hi = index.starts.length - 1;
	let found = -1;
	while (lo <= hi) {
		const mid = (lo + hi) >> 1;
		if (index.starts[mid] <= millis) {
			found = mid;
			lo = mid + 1;
		} else {
			hi = mid - 1;
		}
	}
	if (found < 0) return null;
	if (millis > index.ends[found] + HOLD_AFTER_END_MS) return null;
	return index.positions[found];
}

// Tunable lead (ms) added to the playhead before lookup, to compensate for the
// YouTube iframe clock lagging the audio. Persisted per browser; adjust live
// from the console with setWordLead(ms).
const LEAD_KEY = 'wordHighlightLeadMs';
const DEFAULT_LEAD_MS = 120;
let leadMs: number | null = null;

export function wordLead(): number {
	if (leadMs !== null) return leadMs;
	leadMs = DEFAULT_LEAD_MS;
	try {
		const stored = Number(localStorage.getItem(LEAD_KEY));
		if (localStorage.getItem(LEAD_KEY) !== null && Number.isFinite(stored)) leadMs = stored;
	} catch {
		// storage blocked: keep the default
	}
	return leadMs;
}

export function setWordLead(ms: number): void {
	leadMs = ms;
	try {
		localStorage.setItem(LEAD_KEY, String(ms));
	} catch {
		// session-only
	}
}
