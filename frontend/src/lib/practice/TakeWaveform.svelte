<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import type { ShadowWordScore } from '$lib/shadowScoring';

	// The shadowing card's "native vs you" row, drawn like the reader's
	// ShadowFocus comparison, that doubles as the learner's playback control:
	// live levels while recording, the finished take's envelope after, word
	// ticks once scored, and the played part of the take lit while it plays.
	let {
		textId,
		tokenStart,
		tokenEnd,
		recording,
		levels,
		peaks,
		durationMs,
		takeUrl,
		words = []
	}: {
		textId: string;
		tokenStart: number;
		tokenEnd: number;
		recording: boolean;
		/** Live RMS levels from the recorder while a take is in progress. */
		levels: number[];
		/** The finished take's envelope (0..255 buckets @ 10 Hz). */
		peaks: number[];
		durationMs: number;
		/** Object URL of the take's WAV; null before the first take. */
		takeUrl: string | null;
		words?: ShadowWordScore[];
	} = $props();

	const BARS = 64;

	function resample(source: number[], size = BARS): number[] {
		if (source.length === 0) return Array.from({ length: size }, () => 0);
		return Array.from({ length: size }, (_, i) => {
			const start = Math.floor((i * source.length) / size);
			const end = Math.max(start + 1, Math.floor(((i + 1) * source.length) / size));
			return Math.max(...source.slice(start, end));
		});
	}

	// Same parallel fetch as ShadowFocus: the native player owns playback,
	// this just borrows the stored waveform so both rows span the same width.
	let nativePeaks = $state<number[]>([]);
	$effect(() => {
		const url = `/api/text/${encodeURIComponent(textId)}/audio?start=${tokenStart}&end=${tokenEnd}`;
		nativePeaks = [];
		let cancelled = false;
		void fetch(url)
			.then(async (response) => {
				if (!response.ok || cancelled) return;
				const data = (await response.json()) as { peaks?: number[] };
				if (!cancelled) nativePeaks = data.peaks ?? [];
			})
			.catch(() => {});
		return () => {
			cancelled = true;
		};
	});

	const nativeBars = $derived(resample(nativePeaks));
	const youBars = $derived(
		recording && levels.length > 0
			? resample(levels.map((rms) => (12 + Math.min(88, rms * 320)) * 2.55))
			: peaks.length > 0
				? resample(peaks)
				: Array.from({ length: BARS }, () => 16 * 2.55)
	);

	const ticks = $derived(
		durationMs > 0 && !recording
			? words
					.filter((w) => w.errorType !== 'insertion' && w.errorType !== 'omission' && w.durationMillis > 0)
					.map((w) => Math.min(100, Math.max(0, (w.startMillis / durationMs) * 100)))
			: []
	);

	// --- Playback of the learner's take ----------------------------------
	let audioEl: HTMLAudioElement | undefined = $state();
	let playing = $state(false);
	let progress = $state(0);
	const canPlay = $derived(takeUrl !== null && !recording);

	$effect(() => {
		void takeUrl;
		progress = 0;
	});

	async function togglePlay() {
		if (!audioEl || !canPlay) return;
		if (playing) {
			audioEl.pause();
			return;
		}
		audioEl.currentTime = 0;
		try {
			await audioEl.play();
		} catch {
			/* ignore */
		}
	}

	function onTimeUpdate() {
		if (!audioEl || !audioEl.duration) return;
		progress = audioEl.currentTime / audioEl.duration;
	}
</script>

<audio
	bind:this={audioEl}
	src={takeUrl ?? undefined}
	preload="auto"
	ontimeupdate={onTimeUpdate}
	onplay={() => (playing = true)}
	onpause={() => (playing = false)}
	onended={() => {
		playing = false;
		progress = 0;
	}}
></audio>

<div class="take">
	<div class="heading">
		<p class="label">{m.shadowNativeVsYou()}</p>
		<span class="legend"><i class="native-swatch"></i>{m.shadowNativeLabel()}</span>
		<span class="legend"><i class="you-swatch"></i>{m.shadowYouLabel()}</span>
		{#if ticks.length > 0}
			<span class="legend"><i class="break-swatch"></i>{m.shadowWordBoundaries()}</span>
		{/if}
	</div>
	<div class="row">
		<button
			type="button"
			class="play"
			disabled={!canPlay}
			aria-label={m.shadowPlayYours()}
			aria-pressed={playing}
			onclick={togglePlay}
		>
			{playing ? '❚❚' : '▶'}
		</button>
		<button
			type="button"
			class="comparison"
			class:live={recording}
			class:playing
			disabled={!canPlay}
			tabindex="-1"
			aria-hidden="true"
			onclick={togglePlay}
		>
			<span class="bars native-bars">
				{#each nativeBars as h, i (i)}
					<span class="bar native" style="height: {Math.max(4, (h / 255) * 100)}%"></span>
				{/each}
			</span>
			<span class="bars you-bars">
				{#each youBars as h, i (i)}
					<span
						class="bar you"
						class:played={playing && i / youBars.length < progress}
						style="height: {Math.max(4, (h / 255) * 100)}%"
					></span>
				{/each}
			</span>
			{#each ticks as t, i (i)}
				<span class="tick" style="left: {t}%"></span>
			{/each}
		</button>
	</div>
</div>

<style>
	.take {
		display: flex;
		flex-direction: column;
		gap: 8px;
		width: 100%;
	}

	.heading {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 8px 14px;
	}

	.label {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.legend {
		display: inline-flex;
		align-items: center;
		gap: 5px;
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.04em;
		color: var(--sub-color);
	}

	.legend i {
		display: inline-block;
		width: 13px;
		height: 2px;
	}

	.legend .native-swatch { background: var(--main-color); }
	.legend .you-swatch { background: var(--tier-learning); }
	.legend .break-swatch { width: 1px; height: 11px; background: var(--text-color); opacity: 0.6; }

	.row {
		display: flex;
		align-items: center;
		gap: 12px;
	}

	.play {
		flex: none;
		display: flex;
		align-items: center;
		justify-content: center;
		width: 32px;
		height: 32px;
		border-radius: 999px;
		border: 1px solid var(--tier-learning);
		background: color-mix(in srgb, var(--tier-learning) 12%, transparent);
		color: var(--tier-learning);
		font-family: var(--font-mono);
		font-size: 11px;
		cursor: pointer;
	}

	.play[aria-pressed='true'] {
		background: var(--tier-learning);
		color: var(--bg-color);
	}

	.play:disabled {
		opacity: 0.45;
		cursor: default;
	}

	.play:focus-visible {
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
	}

	.comparison {
		position: relative;
		flex: 1 1 auto;
		height: 46px;
		padding: 0;
		background: none;
		border: none;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
		cursor: pointer;
	}

	.comparison:disabled {
		cursor: default;
	}

	.bars {
		position: absolute;
		inset: 4px 0;
		display: flex;
		align-items: flex-end;
		gap: 2px;
	}

	.bar {
		flex: 1 1 0;
		border-radius: 1px;
	}

	.bar.native { background: var(--main-color); opacity: 0.52; }

	.bar.you {
		background: var(--tier-learning);
		opacity: 0.68;
		transition: height 90ms linear;
	}

	.comparison.live .bar.you,
	.bar.you.played {
		opacity: 1;
	}

	.comparison.playing .bar.you:not(.played) {
		opacity: 0.4;
	}

	.tick {
		position: absolute;
		top: -3px;
		bottom: -3px;
		width: 1px;
		transform: translateX(-0.5px);
		background: color-mix(in srgb, var(--text-color) 65%, transparent);
	}
</style>
