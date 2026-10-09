<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import { m } from '$lib/paraglide/messages.js';
	import {
		COMPACT_BELOW_PX,
		MAX_WAVE_BARS,
		SPEEDS,
		atWindowEnd,
		clamp,
		downsamplePeaks,
		formatTime,
		fractionToTime,
		skipTarget,
		stepSpeed,
		type PlayRange,
		type PlayerMarker,
		type Speed
	} from '$lib/audio/playerLogic';

	export type PlayerWord = { surface: string; startMillis: number; endMillis: number };
	/** `words` are in absolute seconds-as-millis, the same basis as startSec/endSec. */
	export type PlayerLoaded = { words: PlayerWord[]; startSec: number; endSec: number };

	let {
		textId,
		tokenStart,
		tokenEnd,
		preload = true,
		deferred = false,
		layout = 'auto',
		skipSeconds = 2,
		initialLoop = false,
		markers = [],
		range = $bindable(null),
		ontime,
		onloaded,
		onPlayback
	}: {
		textId: string;
		tokenStart: number;
		tokenEnd: number;
		/** Older spelling of `!deferred`. */
		preload?: boolean;
		/** Audio loads on first play instead of on mount. */
		deferred?: boolean;
		/** `auto` goes compact when the player's own width is under 520px. */
		layout?: 'auto' | 'full' | 'compact';
		skipSeconds?: 1 | 2 | 5;
		initialLoop?: boolean;
		/** Coloured ranges under the waveform; click seeks there and plays. Times are absolute seconds. */
		markers?: PlayerMarker[];
		/** A sub-range that plays and loops (word replay). Absolute seconds. */
		range?: PlayRange | null;
		/** Current absolute time, every frame while playing. */
		ontime?: (t: number) => void;
		onloaded?: (info: PlayerLoaded) => void;
		onPlayback?: () => void;
	} = $props();

	type Playback = {
		url: string;
		startMillis: number;
		endMillis: number;
		peaks: number[];
		words?: PlayerWord[];
	};

	let rootEl: HTMLDivElement | undefined = $state();
	let waveEl: HTMLDivElement | undefined = $state();
	let audioEl: HTMLAudioElement | undefined = $state();
	let rootWidth = $state(0);
	let loadState = $state<'idle' | 'loading' | 'ready' | 'unavailable'>('idle');
	let startSec = $state(0);
	let endSec = $state(0);
	let curSec = $state(0);
	let peaks = $state<number[]>([]);
	let playing = $state(false);
	let speed = $state<Speed>(1);
	let loop = $state(untrack(() => initialLoop));
	let hoverFraction = $state<number | null>(null);
	let speedMenuOpen = $state(false);
	let scrubbing = false;
	// Set when playback stops at the end of the window, so the next play
	// rewinds instead of resuming from the parked playhead.
	let finished = false;
	let loadedFor = '';
	let frame = 0;

	const rangeKey = $derived(`${textId}:${tokenStart}-${tokenEnd}`);
	const compact = $derived(layout === 'compact' || (layout === 'auto' && rootWidth > 0 && rootWidth < COMPACT_BELOW_PX));
	const loaded = $derived(loadState === 'ready');
	const duration = $derived(Math.max(0, endSec - startSec));
	const progress = $derived(duration > 0 ? clamp((curSec - startSec) / duration, 0, 1) : 0);
	const bars = $derived(
		loaded && peaks.length > 0
			? downsamplePeaks(peaks, MAX_WAVE_BARS)
			: Array.from({ length: MAX_WAVE_BARS }, () => 76)
	);
	const rangeFraction = $derived(
		range && duration > 0
			? {
					from: clamp((range.start - startSec) / duration, 0, 1),
					to: clamp((range.end - startSec) / duration, 0, 1)
				}
			: null
	);
	const hoverLabel = $derived(
		hoverFraction === null || !loaded ? '' : formatTime(hoverFraction * duration, true)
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
			audioEl.preservesPitch = true;
			audioEl.currentTime = startSec;
			curSec = startSec;
			loadState = 'ready';
			// The API rebases word times to the padded window origin (like the peaks);
			// everything else here (markers, range, seeking) is absolute seconds.
			const words = (playback.words ?? []).map((w) => ({
				...w,
				startMillis: w.startMillis + playback.startMillis,
				endMillis: w.endMillis + playback.startMillis
			}));
			onloaded?.({ words, startSec, endSec });
		} catch {
			if (requestedFor === rangeKey) loadState = 'unavailable';
		}
	}

	function seekTo(t: number) {
		if (!audioEl || !loaded) return;
		const target = clamp(t, startSec, endSec);
		audioEl.currentTime = target;
		curSec = target;
		finished = false;
		ontime?.(target);
	}

	async function startPlayback() {
		if (!audioEl) return;
		const window = range ?? { start: startSec, end: endSec };
		if (finished || audioEl.currentTime < window.start || audioEl.currentTime >= window.end) {
			audioEl.currentTime = window.start;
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

	export async function togglePlay() {
		await ensureLoaded();
		if (!loaded || !audioEl) return;
		if (playing) {
			audioEl.pause();
			return;
		}
		await startPlayback();
	}

	/** Play just this window, e.g. one word; `range` is the bound source of truth. */
	export async function playRange(next: PlayRange) {
		await ensureLoaded();
		if (!loaded || !audioEl) return;
		range = next;
		audioEl.currentTime = next.start;
		curSec = next.start;
		finished = false;
		await startPlayback();
	}

	export function isPlaying() {
		return playing;
	}

	export function toggleLoop() {
		loop = !loop;
	}

	export function reset() {
		audioEl?.pause();
		range = null;
		finished = false;
		if (loaded) seekTo(startSec);
	}

	function tick() {
		if (!audioEl) return;
		curSec = audioEl.currentTime;
		ontime?.(curSec);
		const window = range ?? { start: startSec, end: endSec };
		const at = atWindowEnd(curSec, window, loop);
		if (at === 'restart') audioEl.currentTime = window.start;
		else if (at === 'stop') {
			finished = true;
			audioEl.pause();
			audioEl.currentTime = Math.max(window.start, window.end - 0.01);
			curSec = audioEl.currentTime;
		}
	}

	function frameLoop() {
		tick();
		if (playing) frame = requestAnimationFrame(frameLoop);
	}

	function onPlay() {
		playing = true;
		cancelAnimationFrame(frame);
		frame = requestAnimationFrame(frameLoop);
	}

	function setSpeed(next: Speed) {
		speed = next;
		if (audioEl) audioEl.playbackRate = next;
		speedMenuOpen = false;
	}

	function skip(direction: 1 | -1) {
		if (!loaded || !audioEl) return;
		range = null;
		seekTo(skipTarget(audioEl.currentTime, direction * skipSeconds, startSec, endSec));
	}

	// --- Waveform seeking ----------------------------------------------------
	function fractionAt(clientX: number): number {
		if (!waveEl) return 0;
		const rect = waveEl.getBoundingClientRect();
		return rect.width > 0 ? clamp((clientX - rect.left) / rect.width, 0, 1) : 0;
	}

	function scrubTo(clientX: number) {
		range = null;
		seekTo(fractionToTime(fractionAt(clientX), startSec, endSec));
	}

	function onWavePointerDown(event: PointerEvent) {
		if (!loaded || event.button > 0) return;
		scrubbing = true;
		scrubTo(event.clientX);
		window.addEventListener('pointermove', onScrubMove);
		window.addEventListener('pointerup', onScrubEnd);
		window.addEventListener('pointercancel', onScrubEnd);
	}

	function onScrubMove(event: PointerEvent) {
		if (scrubbing) scrubTo(event.clientX);
		hoverFraction = fractionAt(event.clientX);
	}

	function onScrubEnd() {
		scrubbing = false;
		window.removeEventListener('pointermove', onScrubMove);
		window.removeEventListener('pointerup', onScrubEnd);
		window.removeEventListener('pointercancel', onScrubEnd);
	}

	function onWaveKeydown(event: KeyboardEvent) {
		if (event.ctrlKey || event.metaKey) return;
		if (event.key === 'ArrowLeft') skip(-1);
		else if (event.key === 'ArrowRight') skip(1);
		else return;
		event.preventDefault();
	}

	function playMarker(marker: PlayerMarker, event: Event) {
		event.stopPropagation();
		range = null;
		seekTo(marker.start);
		void startPlayback();
	}

	/**
	 * Ctrl/⌘ + Space, ←/→, ↑/↓. Returns whether it handled the event, so a host
	 * can register it globally (it works while a text input has focus).
	 */
	export function handleShortcut(event: KeyboardEvent): boolean {
		if (!(event.ctrlKey || event.metaKey) || event.altKey) return false;
		switch (event.key) {
			case ' ':
				void togglePlay();
				break;
			case 'ArrowLeft':
				skip(-1);
				break;
			case 'ArrowRight':
				skip(1);
				break;
			case 'ArrowUp':
				setSpeed(stepSpeed(speed, 1));
				break;
			case 'ArrowDown':
				setSpeed(stepSpeed(speed, -1));
				break;
			default:
				return false;
		}
		event.preventDefault();
		return true;
	}

	function onWindowClick(event: MouseEvent) {
		if (speedMenuOpen && !(event.target instanceof Node && rootEl?.querySelector('.speed-wrap')?.contains(event.target))) {
			speedMenuOpen = false;
		}
	}

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && speedMenuOpen) speedMenuOpen = false;
	}

	$effect(() => {
		if (!rootEl) return;
		const observer = new ResizeObserver(([entry]) => (rootWidth = entry.contentRect.width));
		observer.observe(rootEl);
		return () => observer.disconnect();
	});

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
		range = null;
		if (preload && !deferred) void ensureLoaded();
	});

	onDestroy(() => {
		if (typeof cancelAnimationFrame === 'function') cancelAnimationFrame(frame);
		if (typeof window !== 'undefined') onScrubEnd();
	});
</script>

<svelte:window onclick={onWindowClick} onkeydown={onWindowKeydown} />

{#snippet skipIcon(direction: 'back' | 'forward')}
	<svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
		{#if direction === 'back'}
			<path d="M3 12a9 9 0 1 0 3-6.7" /><path d="M3 4v5h5" />
		{:else}
			<path d="M21 12a9 9 0 1 1-3-6.7" /><path d="M21 4v5h-5" />
		{/if}
	</svg>
{/snippet}

{#snippet loopButton(size: number, icon: number, dot: number)}
	<button
		type="button"
		class="loop"
		class:on={loop}
		style="--size:{size}px; --dot:{dot}px"
		aria-pressed={loop}
		aria-label={loop ? m.audioLoopOn() : m.audioLoopOff()}
		title={loop ? m.audioLoopOn() : m.audioLoopOff()}
		onclick={toggleLoop}
	>
		<svg viewBox="0 0 24 24" width={icon} height={icon} fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
			<path d="m17 2 4 4-4 4" /><path d="M3 11v-1a4 4 0 0 1 4-4h14" /><path d="m7 22-4-4 4-4" /><path d="M21 13v1a4 4 0 0 1-4 4H3" />
		</svg>
		{#if loop}<i class="dot" aria-hidden="true"></i>{/if}
	</button>
{/snippet}

<audio
	bind:this={audioEl}
	preload="none"
	ontimeupdate={() => !playing && audioEl && (curSec = audioEl.currentTime)}
	onplay={onPlay}
	onpause={() => (playing = false)}
	onended={() => {
		playing = false;
		finished = true;
	}}
></audio>

<div class="player" class:compact bind:this={rootEl} role="group" aria-label={m.selectionActionListen()}>
	{#if loadState === 'unavailable'}
		<p class="unavailable">{m.selectionAudioUnavailable()}</p>
	{:else}
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div
			class="wave"
			class:idle={!loaded}
			bind:this={waveEl}
			role="slider"
			tabindex={loaded ? 0 : -1}
			aria-label={m.audioSeek()}
			aria-valuemin={0}
			aria-valuemax={Math.round(duration * 10) / 10}
			aria-valuenow={Math.round((curSec - startSec) * 10) / 10}
			aria-valuetext={`${formatTime(curSec - startSec, true)} / ${formatTime(duration, true)}`}
			aria-disabled={!loaded}
			onpointerdown={onWavePointerDown}
			onpointermove={(e) => (hoverFraction = fractionAt(e.clientX))}
			onpointerleave={() => (hoverFraction = null)}
			onkeydown={onWaveKeydown}
		>
			{#if rangeFraction}
				<span
					class="range-box"
					style="left:{rangeFraction.from * 100}%; width:{(rangeFraction.to - rangeFraction.from) * 100}%"
				></span>
			{/if}
			<div class="bars">
				{#each bars as h, i (i)}
					{@const at = (i + 0.5) / bars.length}
					{@const inRange = rangeFraction !== null && at >= rangeFraction.from && at <= rangeFraction.to}
					<span
						class="bar"
						class:played={loaded && at < progress}
						class:in-range={inRange}
						style="height: {loaded ? Math.max(6, (h / 255) * 100) : 30}%"
					></span>
				{/each}
			</div>
			{#if loaded}
				<span class="playhead" style="left:{progress * 100}%"><i></i></span>
				{#if hoverFraction !== null}
					<span class="hover" style="left:{hoverFraction * 100}%"><b>{hoverLabel}</b></span>
				{/if}
			{/if}
		</div>

		{#if markers.length > 0 && loaded && duration > 0}
			<div class="markers">
				{#each markers as marker, i (i)}
					<button
						type="button"
						class="marker"
						tabindex="-1"
						aria-hidden="true"
						style="left:{clamp((marker.start - startSec) / duration, 0, 1) * 100}%; width:{Math.max(0.5, ((marker.end - marker.start) / duration) * 100)}%; background:{marker.color}"
						onpointerdown={(e) => e.stopPropagation()}
						onclick={(e) => playMarker(marker, e)}
					></button>
				{/each}
			</div>
		{/if}

		{#snippet playButton(size: number)}
			<button
				type="button"
				class="play"
				style="--size:{size}px"
				onclick={togglePlay}
				aria-label={m.selectionActionListen()}
				aria-pressed={playing}
				disabled={loadState === 'loading'}
			>
				{loadState === 'loading' ? '…' : playing ? '❚❚' : '▶'}
			</button>
		{/snippet}

		{#if compact}
			<div class="controls">
				<button type="button" class="skip-circle" aria-label={m.audioBack({ n: skipSeconds })} disabled={!loaded} onclick={() => skip(-1)}>
					{@render skipIcon('back')}<span class="n">{skipSeconds}</span>
				</button>
				{@render playButton(40)}
				<button type="button" class="skip-circle" aria-label={m.audioForward({ n: skipSeconds })} disabled={!loaded} onclick={() => skip(1)}>
					{@render skipIcon('forward')}<span class="n">{skipSeconds}</span>
				</button>
				<span class="time">{formatTime(curSec - startSec, false)} / {loaded ? formatTime(duration, false) : '–:––'}</span>
				<span class="spacer"></span>
				<span class="speed-wrap">
					<button
						type="button"
						class="speed-btn"
						class:changed={speed !== 1}
						aria-haspopup="listbox"
						aria-expanded={speedMenuOpen}
						aria-label={m.audioSpeed()}
						onclick={() => (speedMenuOpen = !speedMenuOpen)}
					>{speed}× <small aria-hidden="true">▾</small></button>
					{#if speedMenuOpen}
						<ul class="speed-menu" role="listbox" aria-label={m.audioSpeed()}>
							{#each SPEEDS as value (value)}
								<li role="option" aria-selected={speed === value}>
									<button type="button" class:on={speed === value} onclick={() => setSpeed(value)}>{value}×</button>
								</li>
							{/each}
						</ul>
					{/if}
				</span>
				{@render loopButton(32, 16, 9)}
			</div>
		{:else}
			<div class="controls full">
				<button type="button" class="skip-pill" aria-label={m.audioBack({ n: skipSeconds })} disabled={!loaded} onclick={() => skip(-1)}>↺ {skipSeconds}s</button>
				{@render playButton(44)}
				<button type="button" class="skip-pill" aria-label={m.audioForward({ n: skipSeconds })} disabled={!loaded} onclick={() => skip(1)}>{skipSeconds}s ↻</button>
				{@render loopButton(36, 18, 10)}
				<span class="time">{formatTime(curSec - startSec, true)} / {loaded ? formatTime(duration, true) : '–:––'}</span>
				<span class="spacer"></span>
				<div class="speeds" role="group" aria-label={m.audioSpeed()}>
					{#each SPEEDS as value (value)}
						<button type="button" class:on={speed === value} aria-pressed={speed === value} onclick={() => setSpeed(value)}>{value}×</button>
					{/each}
				</div>
			</div>
		{/if}
	{/if}
</div>

<style>
	.player { width: 100%; min-width: 0; }
	.unavailable { margin: 0; font-family: var(--font-body); font-size: var(--text-body-sm); color: var(--sub-color); }

	.wave { position: relative; height: 56px; cursor: pointer; touch-action: none; user-select: none; }
	.compact .wave { height: 40px; }
	.wave.idle { cursor: default; }
	.wave:focus-visible { outline: var(--focus-ring); outline-offset: var(--focus-offset); }
	.bars { display: flex; align-items: flex-end; gap: 2px; height: 100%; position: relative; }
	.bar { flex: 1 1 0; border-radius: var(--radius-xs); background: color-mix(in srgb, var(--sub-color) 55%, transparent); }
	.wave.idle .bar { background: color-mix(in srgb, var(--sub-color) 40%, transparent); }
	.bar.played { background: var(--main-color); }
	.bar.in-range { background: color-mix(in srgb, var(--tier-learning) 55%, transparent); }
	.bar.in-range.played { background: var(--tier-learning); }
	.range-box {
		position: absolute; top: 0; bottom: 0; pointer-events: none;
		background: color-mix(in srgb, var(--tier-learning) 12%, transparent);
		border-left: 1px solid var(--tier-learning); border-right: 1px solid var(--tier-learning);
	}
	.playhead { position: absolute; bottom: 0; top: -6px; width: 2px; margin-left: -1px; background: var(--text-color); pointer-events: none; }
	.playhead i { position: absolute; top: -5px; left: 50%; width: 10px; height: 10px; margin-left: -5px; border-radius: var(--radius-pill); background: var(--text-color); }
	.hover { position: absolute; top: 0; bottom: 0; width: 1px; background: color-mix(in srgb, var(--main-color) 45%, transparent); pointer-events: none; }
	.hover b {
		position: absolute; bottom: 100%; left: 0; transform: translateX(-50%); margin-bottom: 2px; white-space: nowrap;
		padding: 2px 6px; border-radius: var(--radius-xs); background: var(--main-color); color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		font-weight: 400;
	}

	.markers { position: relative; height: 4px; margin-top: 2px; margin-bottom: -4px; }
	.marker { position: absolute; top: 0; height: 4px; padding: 0; border: 0; border-radius: var(--radius-xs); cursor: pointer; }

	.controls { display: flex; align-items: center; gap: 4px; margin-top: 12px; min-width: 0; }
	.controls.full { gap: 8px; margin-top: 8px; }
	.spacer { flex: 1; }
	.time { font-family: var(--font-mono); font-size: var(--text-label-sm); color: var(--sub-color); font-variant-numeric: tabular-nums; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; margin-left: 4px; }
	.full .time { font-size: var(--text-label-md); }

	.play {
		display: flex; align-items: center; justify-content: center; flex: none;
		width: var(--size); height: var(--size); border-radius: var(--radius-pill); border: 0;
		background: var(--main-color); color: var(--bg-color); font-size: var(--text-body-sm); cursor: pointer;
	}
	.play:disabled { opacity: .6; cursor: wait; }

	.skip-pill {
		height: 32px; padding: 0 10px; border-radius: var(--radius-pill); background: transparent; cursor: pointer;
		border: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		color: var(--main-color); font-family: var(--font-mono);  font-size: var(--text-label-md);  font-weight: 400; white-space: nowrap;
	}
	.skip-pill:hover:not(:disabled) { border-color: var(--main-color); }
	.skip-circle { position: relative; display: flex; align-items: center; justify-content: center; flex: none; width: 32px; height: 32px; padding: 0; border: 0; border-radius: var(--radius-pill); background: transparent; color: var(--main-color); cursor: pointer; }
	.skip-circle .n { position: absolute; font-family: var(--font-mono);  font-size: var(--text-label-sm);  font-weight: 400; }
	.skip-pill:disabled, .skip-circle:disabled { opacity: .45; cursor: default; }

	.loop {
		position: relative; display: flex; align-items: center; justify-content: center; flex: none;
		width: var(--size); height: var(--size); padding: 0; border-radius: var(--radius-pill); cursor: pointer;
		border: 1.5px solid var(--text-color); background: transparent; color: var(--text-color);
	}
	.full .loop { margin-left: 4px; }
	.loop.on { background: var(--text-color); color: var(--bg-color); }
	.dot { position: absolute; top: -2px; right: -2px; width: var(--dot); height: var(--dot); border-radius: var(--radius-pill); background: var(--tier-learning); box-shadow: 0 0 0 2px var(--bg-color); }

	.speeds { display: flex; border: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent); border-radius: var(--radius-sm); overflow: hidden; }
	.speeds button { padding: 7px 8px; border: 0; background: transparent; color: var(--sub-color); font-family: var(--font-mono);  font-size: var(--text-label-sm);  font-weight: 400; cursor: pointer; }
	.speeds button + button { border-left: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent); }
	.speeds button.on { background: var(--main-color); color: var(--bg-color); }

	.speed-wrap { position: relative; }
	.speed-btn { height: 32px; padding: 0 8px; border: 0; border-radius: var(--radius-sm); background: transparent; color: var(--main-color); font-family: var(--font-mono);  font-size: var(--text-label-sm);  font-weight: 400; cursor: pointer; white-space: nowrap; }
	.speed-btn.changed { background: var(--sub-alt-color); }
	.speed-menu {
		position: absolute; bottom: calc(100% + 4px); right: 0; z-index: 5; min-width: 76px; margin: 0; padding: 4px; list-style: none;
		background: var(--sub-alt-color); border: 1px solid var(--sub-color); border-radius: var(--radius-sm);
		box-shadow: var(--elev-popover);
	}
	.speed-menu button { display: block; width: 100%; padding: 6px 8px; border: 0; border-radius: var(--radius-xs); background: transparent; color: var(--text-color); font-family: var(--font-mono);  font-size: var(--text-label-md);  font-weight: 400; text-align: left; cursor: pointer; }
	.speed-menu button.on { background: var(--main-color); color: var(--bg-color); }

	button:focus-visible { outline: var(--focus-ring); outline-offset: var(--focus-offset); }
</style>
