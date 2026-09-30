// m:ss for a video timestamp in milliseconds.
export function formatClock(millis: number | null): string {
	if (millis === null || !Number.isFinite(millis)) return '0:00';
	const total = Math.max(0, Math.round(millis / 1000));
	const mm = Math.floor(total / 60);
	const ss = total % 60;
	return `${mm}:${ss.toString().padStart(2, '0')}`;
}

// "1:31–2:40" for an excerpt range.
export function formatClockRange(startMillis: number, endMillis: number): string {
	return `${formatClock(startMillis)}–${formatClock(endMillis)}`;
}
