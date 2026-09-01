<script lang="ts">
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, selectedText } from '$lib/selection.svelte';
	import { createShadowRecorder } from '$lib/shadowRecorder.svelte';

	let {
		textId,
		content,
		tokens
	}: { textId: string; content: string; tokens: Token[] } = $props();

	const phrase = $derived(selectedText(content, tokens, selection.range));
	const phraseWords = $derived(phrase.split(/\s+/).filter(Boolean));

	// --- Recording + scoring ------------------------------------------------
	type WordScore = { surface: string; accuracyScore: number; errorType: string };
	type ShadowResult = {
		attemptId: string;
		pronScore: number;
		accuracyScore: number;
		fluencyScore: number;
		completenessScore: number;
		words: WordScore[];
		prosodyStatus: 'pending' | 'complete' | 'unavailable';
	};
	type Prosody = { paceRatio: number; rhythmScore: number; intonationScore: number };

	const recorder = createShadowRecorder();

	let phase = $state<'idle' | 'recording' | 'encoding' | 'scoring' | 'done' | 'error'>('idle');
	let errorKey = $state<string | null>(null);
	let result = $state<ShadowResult | null>(null);
	let prosody = $state<Prosody | null>(null);
	let pollTimer: ReturnType<typeof setTimeout> | undefined;
	let capTimer: ReturnType<typeof setTimeout> | undefined;

	// A shadowed line is short. Cap the take so the WAV stays well under the
	// BFF body limit and Azure's 30 s ceiling; the user can also stop sooner.
	const MAX_RECORD_MS = 12_000;

	// Non-insertion scored words, index-aligned to the displayed phrase words.
	const wordScores = $derived(result ? result.words.filter((w) => w.errorType !== 'insertion') : []);

	function scoreClass(score: number): string {
		if (score >= 80) return 'good';
		if (score >= 60) return 'fair';
		return 'poor';
	}

	async function onRecordButton() {
		if (phase === 'recording') {
			await finishRecording();
			return;
		}
		if (phase === 'scoring' || phase === 'encoding') return;

		errorKey = null;
		result = null;
		prosody = null;
		const started = await recorder.start();
		if (!started.ok) {
			phase = 'error';
			errorKey = started.reason === 'denied' ? m.shadowMicDenied() : m.shadowUnsupported();
			selection.recording = false;
			return;
		}
		phase = 'recording';
		selection.recording = true;
		capTimer = setTimeout(() => void finishRecording(), MAX_RECORD_MS);
	}

	async function finishRecording() {
		if (phase !== 'recording') return;
		clearTimeout(capTimer);
		phase = 'encoding';
		selection.recording = false;
		const rec = await recorder.stop();
		if (!rec.ok) {
			phase = 'error';
			errorKey = rec.reason === 'empty' ? m.shadowNoSpeech() : m.shadowAssessFailed();
			return;
		}
		await submit(rec.wav);
	}

	async function submit(wav: Blob) {
		phase = 'scoring';
		const range = selection.range;
		if (!range) {
			phase = 'idle';
			return;
		}
		try {
			const res = await fetch(
				`/api/text/${encodeURIComponent(textId)}/shadow?start=${range.lo}&end=${range.hi}`,
				{ method: 'POST', headers: { 'Content-Type': 'audio/wav' }, body: wav }
			);
			if (!res.ok) {
				phase = 'error';
				errorKey = res.status === 422 ? m.shadowNoSpeech() : m.shadowAssessFailed();
				return;
			}
			result = (await res.json()) as ShadowResult;
			phase = 'done';
			if (result.prosodyStatus === 'pending') pollProsody(result.attemptId, 0);
		} catch {
			phase = 'error';
			errorKey = m.shadowAssessFailed();
		}
	}

	function pollProsody(attemptId: string, tries: number) {
		if (tries >= 10) return;
		pollTimer = setTimeout(async () => {
			try {
				const res = await fetch(
					`/api/text/${encodeURIComponent(textId)}/shadow/${encodeURIComponent(attemptId)}`
				);
				if (!res.ok) return;
				const data = (await res.json()) as { prosodyStatus: string; prosody: Prosody | null };
				if (data.prosodyStatus === 'complete' && data.prosody) {
					prosody = data.prosody;
					if (result) result.prosodyStatus = 'complete';
				} else if (data.prosodyStatus === 'pending') {
					pollProsody(attemptId, tries + 1);
				} else if (result) {
					result.prosodyStatus = 'unavailable';
				}
			} catch {
				/* give up quietly; segmental scores still stand */
			}
		}, 1500);
	}

	function retry() {
		phase = 'idle';
		errorKey = null;
		result = null;
		prosody = null;
	}

	function pct(v: number): string {
		return `${Math.round(v)}%`;
	}

	$effect(() => {
		return () => {
			clearTimeout(pollTimer);
			clearTimeout(capTimer);
			recorder.cancel();
			selection.recording = false;
		};
	});

	// "You" bars: live amplitude while recording, a flat resting row otherwise.
	const youBars = $derived(
		recorder.levels.length > 0
			? recorder.levels.map((rms) => 12 + Math.min(88, rms * 320))
			: Array.from({ length: 40 }, () => 16)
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

	const recording = $derived(phase === 'recording');
	const busy = $derived(phase === 'encoding' || phase === 'scoring');
	const hintText = $derived(
		phase === 'recording'
			? m.shadowRecordingHint()
			: phase === 'encoding'
				? m.shadowEncoding()
				: phase === 'scoring'
					? m.shadowAssessing()
					: m.shadowRecordHint()
	);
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
	<p class="line">
		{#if result && wordScores.length > 0}
			{#each phraseWords as w, i (i)}
				{@const ws = wordScores[i]}
				<span
					class="w {ws ? scoreClass(ws.accuracyScore) : ''}"
					class:missed={ws?.errorType === 'omission'}
				>{w}</span>{' '}
			{/each}
		{:else}
			{phrase}
		{/if}
	</p>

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
			<span class="bars" class:live={recording} aria-hidden="true">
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
			disabled={loadState === 'loading' || recording}
			aria-label={m.selectionActionListen()}
		>
			{nativePlaying ? '❚❚' : '▶'}
		</button>
		<button
			type="button"
			class="recbtn"
			class:on={recording}
			disabled={busy}
			aria-pressed={recording}
			onclick={onRecordButton}
		>
			{recording ? '■' : '●'}
		</button>
		<span class="hint">{hintText}</span>
	</div>

	{#if phase === 'error'}
		<p class="stats err">
			{errorKey}
			<button type="button" class="retry" onclick={retry}>{m.shadowRetry()}</button>
		</p>
	{:else if result}
		<div class="scores">
			<span class="chip"><b>{pct(result.accuracyScore)}</b> {m.shadowScoreAccuracy()}</span>
			<span class="chip"><b>{pct(result.fluencyScore)}</b> {m.shadowScoreFluency()}</span>
			<span class="chip"><b>{pct(result.completenessScore)}</b> {m.shadowScoreCompleteness()}</span>
		</div>
		{#if prosody}
			<p class="stats">
				{m.shadowStats({
					pace: `${prosody.paceRatio.toFixed(2)}×`,
					match: pct(prosody.rhythmScore)
				})}{#if prosody.intonationScore > 0} · {m.shadowIntonationSuffix({ match: pct(prosody.intonationScore) })}{/if}
			</p>
		{:else if result.prosodyStatus === 'pending'}
			<p class="stats muted">{m.shadowProsodyPending()}</p>
		{/if}
	{/if}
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

	.w {
		transition: color 160ms ease;
	}
	.w.good {
		color: var(--text-color);
	}
	.w.fair {
		color: var(--tier-learning);
	}
	.w.poor {
		color: var(--error-color);
	}
	.w.missed {
		color: var(--sub-color);
		text-decoration: underline dotted;
		text-underline-offset: 4px;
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
		transition: height 90ms linear;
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
		cursor: not-allowed;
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

	.recbtn:disabled {
		opacity: 0.55;
		cursor: wait;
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

	.scores {
		display: flex;
		gap: 10px;
		flex-wrap: wrap;
		justify-content: center;
	}

	.chip {
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--sub-color);
		border: 1px solid var(--sub-color);
		border-radius: 999px;
		padding: 5px 10px;
	}

	.chip b {
		color: var(--text-color);
		font-weight: 500;
	}

	.stats {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.06em;
		color: var(--sub-color);
	}

	.stats.muted {
		opacity: 0.7;
	}

	.stats.err {
		color: var(--error-color);
		display: flex;
		align-items: center;
		gap: 12px;
	}

	.retry {
		border: 1px solid currentColor;
		background: none;
		color: inherit;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		padding: 4px 10px;
		border-radius: 999px;
		cursor: pointer;
	}

	.exit:focus-visible,
	.playbtn:focus-visible,
	.recbtn:focus-visible,
	.retry:focus-visible {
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
