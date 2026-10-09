// The assessment meter's y-axis: every CEFR band gets the same height, so the
// scale is piecewise linear in word count rather than linear overall (A1 spans
// 500 words, C1 spans 8,000, and both should read as one band).
//
// Bands come from the server's CEFR markers (vocab.CEFRMarkers), never a
// hardcoded table, so another language's thresholds work unchanged.

export type CefrMarker = { level: string; wordCount: number };
export type CefrBand = { level: string; lo: number; hi: number };

// The top band has no upper marker; give it room above its threshold. Estimates
// are capped server-side at the probe lexicon's size, which is at or below this.
const TOP_BAND_HEADROOM = 1.5;

/** Bands from sorted markers. `preLevel` names the band below the first marker. */
export function buildBands(markers: CefrMarker[], preLevel: string): CefrBand[] {
	const sorted = [...markers].sort((a, b) => a.wordCount - b.wordCount);
	if (sorted.length === 0) return [];
	const bands: CefrBand[] = [{ level: preLevel, lo: 0, hi: sorted[0].wordCount }];
	sorted.forEach((marker, i) => {
		const next = sorted[i + 1];
		bands.push({
			level: marker.level,
			lo: marker.wordCount,
			hi: next ? next.wordCount : marker.wordCount * TOP_BAND_HEADROOM
		});
	});
	return bands;
}

/** Index of the band containing `words` (the top band for anything above it). */
export function bandIndex(bands: CefrBand[], words: number): number {
	let index = 0;
	bands.forEach((band, i) => {
		if (words >= band.lo) index = i;
	});
	return index;
}

/** 0..1 height of `words` on the equal-height-bands scale. */
export function pos01(bands: CefrBand[], words: number): number {
	if (bands.length === 0) return 0;
	const i = bandIndex(bands, words);
	const { lo, hi } = bands[i];
	const within = hi > lo ? Math.min(1, Math.max(0, (words - lo) / (hi - lo))) : 0;
	return Math.min(1, (i + within) / bands.length);
}

/** "2.6k" / "850" -- the meter's compact range labels. */
export function shortCount(words: number): string {
	if (words >= 1000) return `${Math.round(words / 100) / 10}k`;
	return String(Math.round(words / 10) * 10);
}
