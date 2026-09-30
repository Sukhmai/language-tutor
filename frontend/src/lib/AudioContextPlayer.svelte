<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';

	let {
		textId,
		tokenStart,
		tokenEnd,
		preload = true,
		onPlayback
	}: { textId: string; tokenStart: number; tokenEnd: number; preload?: boolean; onPlayback?: () => void } = $props();

	type Playback = { url: string; startMillis: number; endMillis: number; peaks: number[] };

	const SPEEDS: (0.75 | 1 | 1.25)[] = [0.75, 1, 1.25];
	const MAX_WAVE_BARS = 96;

	// The stored envelope has ten peaks per second, which can be far denser
	// than a compact player can render. Preserve the loudest peak in each
	// displayed bucket so short sounds and speech transients stay visible.
	function downsamplePeaks(source: number[], maxBars: number): number[] {
		if (source.length <= maxBars) return source;
		return Array.from({ length: maxBars }, (_, bucket) => {
			const start = Math.floor((bucket * source.length) / maxBars);
			const end = Math.floor(((bucket + 1) * source.length) / maxBars);
			let peak = 0;
			for (let i = start; i < end; i += 1) peak = Math.max(peak, source[i] ?? 0);
			return peak;
		});
	}

	function clock(sec: number): string {
		const s = Math.max(0, Math.floor(sec));
		return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
	}

	let audioEl: HTMLAudioElement | undefined = $state();
	let loadState = $state<'idle' | 'loading' | 'ready' | 'unavailable'>('idle');
	let startSec = $state(0);
	let endSec = $state(0);
	let curSec = $state(0);
	let peaks = $state<number[]>([]);
	let playing = $state(false);
	let speed = $state<0.75 | 1 | 1.25>(1);
	let loop = $state(false);
	// Set when playback stops at the clip end, so the next play rewinds to
	// startSec instead of resuming from the parked playhead just before endSec.
	let finished = false;
	let loadedFor = '';

	const rangeKey = $derived(`${textId}:${tokenStart}-${tokenEnd}`);
	const progress = $derived(
		endSec > startSec ? Math.min(1, Math.max(0, (curSec - startSec) / (endSec - startSec))) : 0
	);
	const bars = $derived(
		peaks.length > 0
			? downsamplePeaks(peaks, MAX_WAVE_BARS)
			: Array.from({ length: 40 }, () => 76)
	);

	async function ensureLoaded() {
		if (loadState === 'loading' || loadState === 'ready' || textId === '' || tokenEnd < tokenStart) return;
		const requestedFor = rangeKey;
		loadState = 'loading';
		try {
			const response = await fetch(
				`/api/text/${encodeURIComponent(textId)}/audio?start=${tokenStart}&end=${tokenEnd}`
			);
			if (!response.ok) throw new Error('audio unavailable');
			const playback = (await response.json()) as Playback;
			if (!audioEl || requestedFor !== rangeKey) return;
			startSec = playback.startMillis / 1000;
			endSec = playback.endMillis / 1000;
			peaks = playback.peaks ?? [];
			audioEl.src = playback.url;
			audioEl.currentTime = startSec;
			curSec = startSec;
			loadState = 'ready';
		} catch {
			if (requestedFor === rangeKey) loadState = 'unavailable';
		}
	}

	async function togglePlay() {
		await ensureLoaded();
		if (loadState !== 'ready' || !audioEl) return;
		if (playing) {
			audioEl.pause();
			return;
		}
		if (finished || audioEl.currentTime < startSec || audioEl.currentTime >= endSec) {
			audioEl.currentTime = startSec;
			finished = false;
		}
		audioEl.playbackRate = speed;
		try {
			await audioEl.play();
			onPlayback?.();
		} catch {
			/* autoplay/interaction guard -- ignore */
		}
	}

	function onTimeUpdate() {
		if (!audioEl) return;
		curSec = audioEl.currentTime;
		if (curSec < endSec) return;
		if (loop) audioEl.currentTime = startSec;
		else {
			finished = true;
			audioEl.pause();
			audioEl.currentTime = Math.max(0, endSec - 0.01);
		}
	}

	function setSpeed(nextSpeed: 0.75 | 1 | 1.25) {
		speed = nextSpeed;
		if (audioEl) audioEl.playbackRate = nextSpeed;
	}

	$effect(() => {
		if (rangeKey === loadedFor) return;
		loadedFor = rangeKey;
		audioEl?.pause();
		loadState = 'idle';
		startSec = 0;
		endSec = 0;
		curSec = 0;
		peaks = [];
		playing = false;
		finished = false;
		if (preload) void ensureLoaded();
	});
</script>

<audio
	bind:this={audioEl}
	preload="none"
	ontimeupdate={onTimeUpdate}
	onplay={() => (playing = true)}
	onpause={() => (playing = false)}
	onended={() => {
		playing = false;
		finished = true;
	}}
></audio>

{#if loadState === 'unavailable'}
	<p class="unavailable">{m.selectionAudioUnavailable()}</p>
{:else}
	<div class="wave" aria-hidden="true">
		{#each bars as h, i (i)}
			<span
				class="bar"
				class:played={i / bars.length < progress}
				style="height: {Math.max(6, (h / 255) * 100)}%"
			></span>
		{/each}
	</div>

	<div class="controls">
		<button type="button" class="play" onclick={togglePlay} aria-label={m.selectionActionListen()} disabled={loadState === 'loading'}>
			{playing ? '❚❚' : '▶'}
		</button>
		<span class="timer">{clock(curSec - startSec)} / {clock(endSec - startSec)}</span>
		<span class="spacer"></span>
		{#each SPEEDS as value (value)}
			<button type="button" class="chip" class:on={speed === value} onclick={() => setSpeed(value)}>{value}×</button>
		{/each}
		<button type="button" class="chip loop" class:on={loop} aria-pressed={loop} onclick={() => (loop = !loop)}>
			{m.selectionLoopToggle()}
		</button>
	</div>
{/if}

<style>
	.unavailable { margin: 0; font-family: var(--font-body); font-size: .8rem; color: var(--sub-color); }
	.wave { display: flex; align-items: flex-end; gap: 2px; height: 38px; }
	.bar { flex: 1 1 0; border-radius: 1px; background: color-mix(in srgb, var(--sub-color) 55%, transparent); }
	.bar.played { background: var(--main-color); }
	.controls { display: flex; align-items: center; gap: 12px; margin-top: 12px; }
	.play { display: flex; align-items: center; justify-content: center; width: 32px; height: 32px; border-radius: 999px; border: 1px solid var(--main-color); background: var(--main-color); color: var(--bg-color); font-family: var(--font-mono); font-size: 11px; cursor: pointer; }
	.play:disabled { opacity: .6; cursor: wait; }
	.timer { font-family: var(--font-mono); font-size: 10px; color: var(--sub-color); }
	.spacer { flex: 1; }
	.chip { padding: 4px 7px; border-radius: 3px; border: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent); background: none; color: var(--sub-color); font-family: var(--font-mono); font-size: 9.5px; letter-spacing: .04em; cursor: pointer; }
	.chip.on { background: var(--main-color); border-color: var(--main-color); color: var(--bg-color); }
	.chip.loop.on { background: color-mix(in srgb, var(--tier-learning) 16%, transparent); border-color: var(--tier-learning); color: var(--tier-learning); }
	.chip:focus-visible, .play:focus-visible { outline: 1px solid var(--main-color); outline-offset: 2px; }
</style>
