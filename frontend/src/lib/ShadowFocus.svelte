<script lang="ts">
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, selectedText } from '$lib/selection.svelte';

	let {
		textId,
		content,
		tokens
	}: { textId: string; content: string; tokens: Token[] } = $props();

	const phrase = $derived(selectedText(content, tokens, selection.range));

	// "You" track is a stand-in until real recording lands: a stable pseudo
	// shape, not amplitude.
	const youBars = Array.from({ length: 40 }, (_, i) =>
		20 + Math.round(60 * Math.abs(Math.sin(i * 1.3 + 0.6)))
	);

	// --- Native clip (real audio + real peaks) ---------------------------
	type Playback = { url: string; startMillis: number; endMillis: number; peaks: number[] };

	let audioEl: HTMLAudioElement | undefined = $state();
	let loadState = $state<'idle' | 'loading' | 'ready' | 'unavailable'>('idle');
	let startSec = 0;
	let endSec = 0;
	let nativePlaying = $state(false);
	let peaks = $state<number[]>([]);

	const nativeBars = $derived(
		peaks.length > 0 ? peaks : Array.from({ length: 40 }, () => 60)
	);

	async function ensureLoaded() {
		if (loadState === 'loading' || loadState === 'ready') return;
		const range = selection.range;
		if (!range) return;
		loadState = 'loading';
		try {
			const res = await fetch(
				`/api/text/${encodeURIComponent(textId)}/audio?start=${range.lo}&end=${range.hi}`
			);
			if (!res.ok) throw new Error('audio unavailable');
			const data = (await res.json()) as Playback;
			if (!audioEl) return;
			startSec = data.startMillis / 1000;
			endSec = data.endMillis / 1000;
			peaks = data.peaks ?? [];
			audioEl.src = data.url;
			audioEl.currentTime = startSec;
			loadState = 'ready';
		} catch {
			loadState = 'unavailable';
		}
	}

	async function togglePlay() {
		await ensureLoaded();
		if (loadState !== 'ready' || !audioEl) return;
		if (nativePlaying) {
			audioEl.pause();
			return;
		}
		audioEl.currentTime = startSec;
		try {
			await audioEl.play();
		} catch {
			/* ignore */
		}
	}

	function onTimeUpdate() {
		if (!audioEl) return;
		if (audioEl.currentTime >= endSec) {
			audioEl.pause();
			audioEl.currentTime = Math.max(0, endSec - 0.01);
		}
	}

	$effect(() => {
		void ensureLoaded();
	});

	// The reading column can be far taller than the viewport, so pin the
	// takeover to the viewport and align it to <main>'s horizontal box rather
	// than covering the whole (scrollable) column with position: absolute.
	let box = $state({ left: 0, width: 0 });
	$effect(() => {
		const main = document.querySelector('main');
		if (!main) return;
		const update = () => {
			const r = main.getBoundingClientRect();
			box = { left: r.left, width: r.width };
		};
		update();
		window.addEventListener('resize', update);
		window.addEventListener('scroll', update, true);
		return () => {
			window.removeEventListener('resize', update);
			window.removeEventListener('scroll', update, true);
		};
	});
</script>

<div
	class="takeover"
	data-selection-ui
	role="dialog"
	aria-modal="true"
	aria-label={m.selectionActionShadow()}
	style="left: {box.left}px; width: {box.width}px"
>
	<button type="button" class="exit" onclick={() => selection.closeFocus()}>
		{m.shadowExit()} ×
	</button>

	<p class="eyebrow">{m.shadowEyebrow()}</p>
	<p class="line">{phrase}</p>

	<audio
		bind:this={audioEl}
		preload="none"
		ontimeupdate={onTimeUpdate}
		onplay={() => (nativePlaying = true)}
		onpause={() => (nativePlaying = false)}
		onended={() => (nativePlaying = false)}
	></audio>

	<div class="stack">
		<div class="row">
			<span class="rlabel native">{m.shadowNativeLabel()}</span>
			<span class="bars" aria-hidden="true">
				{#each nativeBars as h, i (i)}
					<span class="bar native" style="height: {Math.max(6, (h / 255) * 100)}%"></span>
				{/each}
			</span>
		</div>
		<div class="row">
			<span class="rlabel you">{m.shadowYouLabel()}</span>
			<span class="bars" class:live={selection.recording} aria-hidden="true">
				{#each youBars as h, i (i)}
					<span class="bar you" style="height: {h}%"></span>
				{/each}
			</span>
		</div>
	</div>

	<div class="ctrls">
		<button
			type="button"
			class="playbtn"
			onclick={togglePlay}
			disabled={loadState === 'loading'}
			aria-label={m.selectionActionListen()}
		>
			{nativePlaying ? '❚❚' : '▶'}
		</button>
		<button
			type="button"
			class="recbtn"
			class:on={selection.recording}
			aria-pressed={selection.recording}
			onclick={() => (selection.recording = !selection.recording)}
		>
			{selection.recording ? '■' : '●'}
		</button>
		<span class="hint">
			{selection.recording ? m.shadowRecordingHint() : m.shadowRecordHint()}
		</span>
	</div>

	<p class="stats">{m.shadowStats({ pace: '0.9×', match: '71%' })}</p>
</div>

<style>
	.takeover {
		position: fixed;
		top: 0;
		bottom: 0;
		z-index: 40;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 26px;
		padding: 56px;
		background: var(--bg-color);
		animation: sel-take-in 180ms ease;
	}

	.exit {
		position: absolute;
		top: 20px;
		right: 22px;
		border: none;
		background: none;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		cursor: pointer;
	}

	.eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.line {
		margin: 0;
		max-width: 620px;
		text-align: center;
		font-family: var(--font-display);
		font-size: 29px;
		font-weight: 400;
		line-height: 1.35;
		color: var(--text-color);
	}

	.stack {
		display: flex;
		flex-direction: column;
		gap: 14px;
		width: 520px;
		max-width: 100%;
	}

	.row {
		display: flex;
		align-items: center;
		gap: 14px;
	}

	.rlabel {
		flex: 0 0 74px;
		font-family: var(--font-mono);
		font-size: 9.5px;
		letter-spacing: 0.1em;
		text-transform: uppercase;
	}

	.rlabel.native {
		color: var(--sub-color);
	}

	.rlabel.you {
		color: var(--tier-learning);
	}

	.bars {
		flex: 1 1 auto;
		display: flex;
		align-items: flex-end;
		gap: 2px;
		height: 34px;
	}

	.bar {
		flex: 1 1 0;
		border-radius: 1px;
	}

	.bar.native {
		background: var(--sub-color);
	}

	.bar.you {
		background: var(--tier-learning);
		opacity: 0.5;
	}

	.bars.live .bar.you {
		opacity: 1;
	}

	.ctrls {
		display: flex;
		align-items: center;
		gap: 18px;
	}

	.playbtn {
		display: flex;
		align-items: center;
		justify-content: center;
		width: 44px;
		height: 44px;
		border-radius: 999px;
		border: 1px solid var(--sub-color);
		background: none;
		color: var(--main-color);
		font-family: var(--font-mono);
		font-size: 13px;
		cursor: pointer;
	}

	.playbtn:disabled {
		opacity: 0.6;
		cursor: wait;
	}

	.recbtn {
		display: flex;
		align-items: center;
		justify-content: center;
		width: 64px;
		height: 64px;
		border-radius: 999px;
		border: 1px solid var(--tier-learning);
		background: color-mix(in srgb, var(--tier-learning) 12%, transparent);
		color: var(--tier-learning);
		font-family: var(--font-mono);
		font-size: 18px;
		cursor: pointer;
	}

	.recbtn.on {
		background: var(--tier-learning);
		color: var(--bg-color);
		animation: sel-rec-pulse 1.4s ease-in-out infinite;
	}

	.hint {
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.06em;
		color: var(--sub-color);
	}

	.stats {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.06em;
		color: var(--sub-color);
	}

	.exit:focus-visible,
	.playbtn:focus-visible,
	.recbtn:focus-visible {
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
	}

	@keyframes sel-take-in {
		from {
			opacity: 0;
			transform: translateY(4px);
		}
		to {
			opacity: 1;
			transform: none;
		}
	}

	@keyframes sel-rec-pulse {
		0% {
			transform: scale(1);
		}
		50% {
			transform: scale(1.06);
		}
		100% {
			transform: scale(1);
		}
	}
</style>
