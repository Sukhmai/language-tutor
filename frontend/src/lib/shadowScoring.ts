// Client-side shape of a scored shadowing take, as returned by the BFF's
// /api/text/[id]/shadow endpoints, plus the prosody poll both the reader
// takeover and the video practice card use.
import type { WordScore as FeedbackWord } from '$lib/shadowFeedback';

export type ShadowWordScore = FeedbackWord & { startMillis: number; durationMillis: number };

export type ShadowResult = {
	attemptId: string;
	pronScore: number;
	accuracyScore: number;
	fluencyScore: number;
	completenessScore: number;
	words: ShadowWordScore[];
	prosodyStatus: 'pending' | 'complete' | 'unavailable';
};

export type ShadowProsody = {
	paceRatio: number;
	rhythmScore: number;
	intonationScore: number;
	nativePitch?: number[];
	learnerPitch?: number[];
};

/**
 * Prosody is scored after the segmental result lands. Polls until it's
 * complete or unavailable (≤10 tries, 1.5 s apart) and reports the outcome;
 * a network failure gives up quietly since the segmental scores still stand.
 * Returns a cancel function.
 */
export function pollProsody(
	textId: string,
	attemptId: string,
	onDone: (status: 'complete' | 'unavailable', prosody: ShadowProsody | null) => void
): () => void {
	let timer: ReturnType<typeof setTimeout> | undefined;
	let cancelled = false;
	const attempt = (tries: number) => {
		if (tries >= 10) return;
		timer = setTimeout(async () => {
			try {
				const res = await fetch(
					`/api/text/${encodeURIComponent(textId)}/shadow/${encodeURIComponent(attemptId)}`
				);
				if (!res.ok || cancelled) return;
				const data = (await res.json()) as { prosodyStatus: string; prosody: ShadowProsody | null };
				if (cancelled) return;
				if (data.prosodyStatus === 'complete' && data.prosody) onDone('complete', data.prosody);
				else if (data.prosodyStatus === 'pending') attempt(tries + 1);
				else onDone('unavailable', null);
			} catch {
				/* give up quietly */
			}
		}, 1500);
	};
	attempt(0);
	return () => {
		cancelled = true;
		clearTimeout(timer);
	};
}
