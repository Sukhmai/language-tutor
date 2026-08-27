<script lang="ts">
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, selectedTokens } from '$lib/selection.svelte';
	import { vocabularyKey } from '$lib/textReport';
	import { posLabel, tenseLabel, moodLabel, personLabel, numberLabel } from '$lib/wordLabels';

	let {
		textId,
		content,
		tokens,
		savedSenses
	}: {
		textId: string;
		content: string;
		tokens: Token[];
		savedSenses: Record<string, string>;
	} = $props();

	const sel = $derived(selectedTokens(tokens, selection.range));
	const words = $derived(sel.filter((t) => t.pos !== 'PUNCT'));
	const analyzed = $derived(words.filter((t) => t.pos || t.tense || t.number));
	const newCount = $derived(
		words.filter((t) => savedSenses[vocabularyKey(t)] === undefined).length
	);

	const eyebrow = $derived(
		selection.action === 'listen'
			? m.selectionCardListen()
			: selection.action === 'translate'
				? m.selectionCardTranslation()
				: m.selectionCardGrammar()
	);

	// --- Grammar -------------------------------------------------------------
	const grammarRows = $derived(
		analyzed.slice(0, 4).map((t) => ({
			surface: t.surface,
			labels: [
				posLabel(t.pos),
				tenseLabel(t.tense),
				moodLabel(t.mood),
				personLabel(t.person),
				numberLabel(t.number)
			]
				.filter(Boolean)
				.join(' · ')
		}))
	);
	const grammarMore = $derived(Math.max(0, analyzed.length - 4));

	// --- Translate (mock: stitched per-token glosses) ----------------------
	const roughGloss = $derived(
		words
			.map((t) => t.translation)
			.filter(Boolean)
			.join(' ')
	);

	// --- Listen (wired) ---------------------------------------------------
	type Playback = {
		url: string;
		startMillis: number;
		endMillis: number;
		peaks: number[];
		peakHz: number;
	};

	const SPEEDS: (0.75 | 1 | 1.25)[] = [0.75, 1, 1.25];

	let audioEl: HTMLAudioElement | undefined = $state();
	let loadState = $state<'idle' | 'loading' | 'ready' | 'unavailable'>('idle');
	let startSec = $state(0);
	let endSec = $state(0);
	let curSec = $state(0);
	let peaks = $state<number[]>([]);
	let loadedFor = '';

	const progress = $derived(
		endSec > startSec ? Math.min(1, Math.max(0, (curSec - startSec) / (endSec - startSec))) : 0
	);
	const bars = $derived(peaks.length > 0 ? peaks : Array.from({ length: 40 }, () => 76));

	function clock(sec: number): string {
		const s = Math.max(0, Math.floor(sec));
		return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
	}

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
			curSec = startSec;
			loadState = 'ready';
		} catch {
			loadState = 'unavailable';
		}
	}

	async function togglePlay() {
		await ensureLoaded();
		if (loadState !== 'ready' || !audioEl) return;
		if (selection.playing) {
			audioEl.pause();
			return;
		}
		if (audioEl.currentTime < startSec || audioEl.currentTime >= endSec) {
			audioEl.currentTime = startSec;
		}
		audioEl.playbackRate = selection.speed;
		try {
			await audioEl.play();
		} catch {
			/* autoplay/interaction guard -- ignore */
		}
	}

	function onTimeUpdate() {
		if (!audioEl) return;
		curSec = audioEl.currentTime;
		if (curSec >= endSec) {
			if (selection.loop) {
				audioEl.currentTime = startSec;
			} else {
				audioEl.pause();
				audioEl.currentTime = Math.max(0, endSec - 0.01);
			}
		}
	}

	function setSpeed(s: 0.75 | 1 | 1.25) {
		selection.speed = s;
		if (audioEl) audioEl.playbackRate = s;
	}

	// Reset when the selection moves; preload audio the moment Listen is shown.
	$effect(() => {
		const r = selection.range;
		const key = r ? `${r.lo}-${r.hi}` : '';
		if (key !== loadedFor) {
			loadedFor = key;
			loadState = 'idle';
			peaks = [];
			curSec = 0;
			startSec = 0;
			endSec = 0;
			audioEl?.pause();
			selection.playing = false;
		}
		if (selection.action === 'listen' && loadState === 'idle') void ensureLoaded();
	});
</script>

<div class="card" role="group" aria-label={eyebrow}>
	<p class="eyebrow">{eyebrow}</p>

	{#if selection.action === 'listen'}
		<audio
			bind:this={audioEl}
			preload="none"
			ontimeupdate={onTimeUpdate}
			onplay={() => (selection.playing = true)}
			onpause={() => (selection.playing = false)}
			onended={() => (selection.playing = false)}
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
				<button
					type="button"
					class="play"
					onclick={togglePlay}
					aria-label={m.selectionActionListen()}
					disabled={loadState === 'loading'}
				>
					{selection.playing ? '❚❚' : '▶'}
				</button>
				<span class="timer">{clock(curSec - startSec)} / {clock(endSec - startSec)}</span>
				<span class="spacer"></span>
				{#each SPEEDS as s (s)}
					<button
						type="button"
						class="chip"
						class:on={selection.speed === s}
						onclick={() => setSpeed(s)}
					>
						{s}×
					</button>
				{/each}
				<button
					type="button"
					class="chip loop"
					class:on={selection.loop}
					aria-pressed={selection.loop}
					onclick={() => (selection.loop = !selection.loop)}
				>
					{m.selectionLoopToggle()}
				</button>
			</div>
		{/if}
	{:else if selection.action === 'translate'}
		<p class="translation">{roughGloss || m.selectionTranslationPending()}</p>
		<p class="sub">{m.selectionWordSummary({ words: words.length, new: newCount })}</p>
	{:else}
		<div class="grammar">
			{#each grammarRows as row (row.surface)}
				<div class="grow">
					<span class="surface">{row.surface}</span>
					<span class="labels">{row.labels}</span>
				</div>
			{/each}
			{#if grammarMore > 0}
				<p class="sub">{m.selectionGrammarMore({ count: grammarMore })}</p>
			{/if}
		</div>
	{/if}
</div>

<style>
	.card {
		width: 396px;
		margin-top: 6px;
		padding: 14px;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 5px;
		box-shadow: 0 12px 32px color-mix(in srgb, var(--text-color) 22%, transparent);
		animation: sel-card-in 140ms ease;
	}

	.eyebrow {
		margin: 0 0 10px;
		font-family: var(--font-mono);
		font-size: 9.5px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.unavailable {
		margin: 0;
		font-family: var(--font-body);
		font-size: 0.8rem;
		color: var(--sub-color);
	}

	/* Listen */
	.wave {
		display: flex;
		align-items: flex-end;
		gap: 2px;
		height: 38px;
	}

	.bar {
		flex: 1 1 0;
		border-radius: 1px;
		background: color-mix(in srgb, var(--sub-color) 55%, transparent);
	}

	.bar.played {
		background: var(--main-color);
	}

	.controls {
		display: flex;
		align-items: center;
		gap: 12px;
		margin-top: 12px;
	}

	.play {
		display: flex;
		align-items: center;
		justify-content: center;
		width: 32px;
		height: 32px;
		border-radius: 999px;
		border: 1px solid var(--main-color);
		background: var(--main-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: 11px;
		cursor: pointer;
	}

	.play:disabled {
		opacity: 0.6;
		cursor: wait;
	}

	.timer {
		font-family: var(--font-mono);
		font-size: 10px;
		color: var(--sub-color);
	}

	.spacer {
		flex: 1;
	}

	.chip {
		padding: 4px 7px;
		border-radius: 3px;
		border: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		background: none;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 9.5px;
		letter-spacing: 0.04em;
		cursor: pointer;
	}

	.chip.on {
		background: var(--main-color);
		border-color: var(--main-color);
		color: var(--bg-color);
	}

	.chip.loop.on {
		background: color-mix(in srgb, var(--tier-learning) 16%, transparent);
		border-color: var(--tier-learning);
		color: var(--tier-learning);
	}

	.chip:focus-visible,
	.play:focus-visible {
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
	}

	/* Translate */
	.translation {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 17px;
		line-height: 1.4;
		color: var(--text-color);
	}

	.sub {
		margin: 10px 0 0;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.04em;
		color: var(--sub-color);
	}

	/* Grammar */
	.grammar {
		display: flex;
		flex-direction: column;
		gap: 9px;
	}

	.grow {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 10px;
	}

	.surface {
		font-family: var(--font-display);
		font-style: italic;
		font-size: 15px;
		color: var(--text-color);
	}

	.labels {
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.03em;
		color: var(--label-mood);
		text-align: right;
	}

	.grammar .sub {
		margin: 0;
	}

	@keyframes sel-card-in {
		from {
			opacity: 0;
			transform: translateY(4px);
		}
		to {
			opacity: 1;
			transform: none;
		}
	}
</style>
