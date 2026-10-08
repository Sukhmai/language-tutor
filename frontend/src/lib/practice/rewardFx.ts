// Reward feedback for the video practice runner: a tiny WebAudio synth (no
// audio files) and Web Animations helpers. Ported from the design handoff's
// runner at the "moderate" intensity.
//
// Motion: under prefers-reduced-motion every transform (pop, shake, scale,
// slide) is skipped. Colour changes are plain state styles in the runner, so
// they still happen.

// --- sound -----------------------------------------------------------------

let ctx: AudioContext | null = null;
let soundOn = true;

export function setSoundOn(on: boolean) {
	soundOn = on;
}

// Browsers only let an AudioContext start from a user gesture, so the runner
// calls this from its first click/keypress (Begin, an answer).
export function unlockAudio(): AudioContext | null {
	if (typeof window === 'undefined') return null;
	if (!ctx) {
		const Ctor =
			window.AudioContext ??
			(window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
		ctx = Ctor ? new Ctor() : null;
	}
	if (ctx?.state === 'suspended') void ctx.resume();
	return ctx;
}

function tone(freq: number, at: number, dur: number, type: OscillatorType = 'sine', vol = 0.07) {
	if (!soundOn) return;
	const c = unlockAudio();
	if (!c) return;
	const t = c.currentTime + at;
	const osc = c.createOscillator();
	const gain = c.createGain();
	osc.type = type;
	osc.frequency.setValueAtTime(freq, t);
	gain.gain.setValueAtTime(0.0001, t);
	gain.gain.exponentialRampToValueAtTime(vol, t + 0.012);
	gain.gain.exponentialRampToValueAtTime(0.0001, t + dur);
	osc.connect(gain).connect(c.destination);
	osc.start(t);
	osc.stop(t + dur + 0.05);
}

// C major pentatonic, C5 up to C6: each correct answer in a streak steps up.
const PENTATONIC = [523.25, 587.33, 659.25, 783.99, 880, 1046.5];

export const sfx = {
	correct(combo: number) {
		const f = PENTATONIC[Math.min(Math.max(combo, 1) - 1, PENTATONIC.length - 1)];
		tone(f, 0, 0.35, 'sine', 0.08);
		tone(f * 1.5, 0.07, 0.4, 'sine', 0.05);
		tone(f * 2, 0.07, 0.25, 'triangle', 0.015);
	},
	wrong() {
		tone(220, 0, 0.18, 'triangle', 0.06);
		tone(185, 0.09, 0.26, 'triangle', 0.05);
	},
	section() {
		[523.25, 659.25, 783.99].forEach((f, i) => tone(f, i * 0.09, 0.5, 'sine', 0.07));
		tone(1046.5, 0.3, 0.7, 'sine', 0.035);
	},
	tick(i: number) {
		tone(880 + i * 40, 0, 0.08, 'sine', 0.025);
	},
	complete() {
		[523.25, 659.25, 783.99, 1046.5].forEach((f) => tone(f, 0, 1.4, 'sine', 0.05));
		[1318.5, 1568].forEach((f, i) => tone(f, 0.18 + i * 0.12, 0.9, 'sine', 0.025));
	}
};

// --- motion ----------------------------------------------------------------

export function reducedMotion(): boolean {
	return typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

const BACK_OUT = 'cubic-bezier(.3,1.5,.5,1)';
const RING_FROM = '0 0 0 0 color-mix(in srgb, var(--success-color) 45%, transparent)';
const RING_TO = '0 0 0 12px color-mix(in srgb, var(--success-color) 0%, transparent)';

function animate(el: Element | null | undefined, frames: Keyframe[], options: KeyframeAnimationOptions) {
	if (!el || typeof (el as HTMLElement).animate !== 'function') return;
	(el as HTMLElement).animate(frames, options);
}

// The answered element (chosen option, blank or line) on a correct answer:
// a small pop and a ring in the correct colour.
export function fxCorrectTarget(el: Element | null | undefined) {
	if (reducedMotion()) return;
	animate(el, [{ transform: 'scale(1)' }, { transform: 'scale(1.04)' }, { transform: 'scale(1)' }], {
		duration: 280,
		easing: 'cubic-bezier(.3,1.6,.5,1)'
	});
	animate(el, [{ boxShadow: RING_FROM }, { boxShadow: RING_TO }], { duration: 650, easing: 'ease-out' });
}

export function fxWrongTarget(el: Element | null | undefined) {
	if (reducedMotion()) return;
	animate(
		el,
		[0, -6, 6, -3.6, 3.6, 0].map((x) => ({ transform: `translateX(${x}px)` })),
		{ duration: 340, easing: 'ease-out' }
	);
}

export function fxPill(el: Element | null | undefined, correct: boolean) {
	if (reducedMotion()) {
		animate(el, [{ opacity: 0 }, { opacity: 1 }], { duration: 200 });
		return;
	}
	animate(
		el,
		correct
			? [{ opacity: 0, transform: 'translateY(8px) scale(.85)' }, { opacity: 1, transform: 'none' }]
			: [{ opacity: 0, transform: 'translateY(6px)' }, { opacity: 1, transform: 'none' }],
		{ duration: correct ? 260 : 200, easing: correct ? BACK_OUT : 'ease-out' }
	);
}

// The header arc's answered segment swells with a green glow.
export function fxArcSegment(el: Element | null | undefined) {
	const glow = 'color-mix(in srgb, var(--success-color) 90%, transparent)';
	const none = 'color-mix(in srgb, var(--success-color) 0%, transparent)';
	const frames: Keyframe[] = reducedMotion()
		? [{ boxShadow: `0 0 0 ${none}` }, { boxShadow: `0 0 10px ${glow}` }, { boxShadow: `0 0 0 ${none}` }]
		: [
				{ transform: 'scaleY(1)', boxShadow: `0 0 0 ${none}` },
				{ transform: 'scaleY(3)', boxShadow: `0 0 10px ${glow}` },
				{ transform: 'scaleY(1)', boxShadow: `0 0 0 ${none}` }
			];
	animate(el, frames, { duration: 520, easing: 'ease-out' });
}

// Footer streak: the count pops and flashes green; the newest bar grows.
export function fxStreak(count: Element | null | undefined, newestBar: Element | null | undefined) {
	const motion = !reducedMotion();
	animate(
		count,
		motion
			? [
					{ transform: 'scale(1.5)', color: 'var(--success-color)' },
					{ transform: 'scale(1)', color: 'var(--main-color)' }
				]
			: [{ color: 'var(--success-color)' }, { color: 'var(--main-color)' }],
		{ duration: 420, easing: BACK_OUT }
	);
	if (motion) {
		animate(newestBar, [{ transform: 'scaleY(0)' }, { transform: 'scaleY(1)' }], {
			duration: 300,
			easing: BACK_OUT
		});
	}
}

// Fades an element up from 8px, for staged reveals.
export function fxRevealUp(el: Element | null | undefined, delay: number) {
	animate(
		el,
		reducedMotion()
			? [{ opacity: 0 }, { opacity: 1 }]
			: [{ opacity: 0, transform: 'translateY(8px)' }, { opacity: 1, transform: 'none' }],
		{ duration: 380, delay, easing: 'cubic-bezier(.2,.8,.2,1)', fill: 'backwards' }
	);
}

// Fills an interstitial's section segments left to right, in turn.
export function fxFillSegments(segs: Element[], stagger = 110) {
	segs.forEach((el, i) =>
		animate(
			el,
			reducedMotion()
				? [{ opacity: 0 }, { opacity: 1 }]
				: [{ transform: 'scaleX(0)' }, { transform: 'scaleX(1)' }],
			{ duration: 260, delay: 160 + i * stagger, easing: 'ease-out', fill: 'backwards' }
		)
	);
}

// Lights a finished set's arc segment by segment from the rule colour to its
// outcome colour, ticking as each lands. Returns when the last one lands, in ms.
export function fxLightArc(segs: HTMLElement[], stagger = 130, startDelay = 200): number {
	const motion = !reducedMotion();
	segs.forEach((el, i) => {
		const to = getComputedStyle(el).backgroundColor;
		const from = 'var(--rule)';
		const delay = startDelay + i * stagger;
		animate(
			el,
			motion
				? [
						{ background: from, transform: 'scaleY(.4)' },
						{ background: to, transform: 'scaleY(1.25)' },
						{ background: to, transform: 'scaleY(1)' }
					]
				: [{ background: from }, { background: to }],
			{ duration: 360, delay, easing: 'ease-out', fill: 'backwards' }
		);
		window.setTimeout(() => sfx.tick(i), delay);
	});
	return startDelay + segs.length * stagger;
}
