// Pure helpers behind AudioContextPlayer: kept out of the component so the
// range/skip/loop rules and display formatting can be unit-tested.

export const SPEEDS = [0.5, 0.6, 0.75, 0.9, 1, 1.25] as const;
export type Speed = (typeof SPEEDS)[number];
export type PlayRange = { start: number; end: number };
export type PlayerMarker = { start: number; end: number; color: string };

export const COMPACT_BELOW_PX = 520;
export const MAX_WAVE_BARS = 96;

// The stored envelope has ten peaks per second, which can be far denser than
// a compact player can render. Keep the loudest peak in each displayed bucket
// so short sounds and speech transients stay visible.
export function downsamplePeaks(source: number[], maxBars: number): number[] {
	if (source.length <= maxBars) return source;
	return Array.from({ length: maxBars }, (_, bucket) => {
		const start = Math.floor((bucket * source.length) / maxBars);
		const end = Math.floor(((bucket + 1) * source.length) / maxBars);
		let peak = 0;
		for (let i = start; i < end; i += 1) peak = Math.max(peak, source[i] ?? 0);
		return peak;
	});
}

/** 0:01.4 (tenths) for the full layout, 0:01 for compact. */
export function formatTime(sec: number, tenths: boolean): string {
	const clamped = Math.max(0, sec);
	const whole = Math.floor(clamped);
	const base = `${Math.floor(whole / 60)}:${String(whole % 60).padStart(2, '0')}`;
	return tenths ? `${base}.${Math.floor((clamped - whole) * 10)}` : base;
}

export function clamp(value: number, lo: number, hi: number): number {
	return Math.min(hi, Math.max(lo, value));
}

/** The next speed in the list, stopping at either end. */
export function stepSpeed(current: Speed, direction: 1 | -1): Speed {
	const i = SPEEDS.indexOf(current);
	return SPEEDS[clamp(i + direction, 0, SPEEDS.length - 1)];
}

/** A skip target within the clip, in absolute seconds. */
export function skipTarget(current: number, delta: number, clipStart: number, clipEnd: number): number {
	return clamp(current + delta, clipStart, clipEnd);
}

/** Absolute seconds for a 0..1 position across the waveform. */
export function fractionToTime(fraction: number, clipStart: number, clipEnd: number): number {
	return clipStart + clamp(fraction, 0, 1) * (clipEnd - clipStart);
}

/**
 * What to do when the playhead reaches the end of the active window (the
 * range if one is set, else the clip): loop jumps back, otherwise stop.
 */
export function atWindowEnd(
	current: number,
	window: PlayRange,
	loop: boolean
): 'continue' | 'restart' | 'stop' {
	if (current < window.end) return 'continue';
	return loop ? 'restart' : 'stop';
}

/** Padded word-replay window, clamped to the clip. */
export function wordRange(
	start: number,
	end: number,
	clipStart: number,
	clipEnd: number,
	padBefore = 0.04,
	padAfter = 0.06
): PlayRange {
	return { start: Math.max(clipStart, start - padBefore), end: Math.min(clipEnd, end + padAfter) };
}
