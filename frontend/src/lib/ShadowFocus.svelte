<script lang="ts">
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, selectedText } from '$lib/selection.svelte';
	import { createShadowRecorder } from '$lib/shadowRecorder.svelte';
	import {
		takeaway,
		worstPhonemes,
		missedWords,
		type WordScore as FeedbackWord
	} from '$lib/shadowFeedback';

	let {
		textId,
		content,
		tokens
	}: { textId: string; content: string; tokens: Token[] } = $props();

	const phrase = $derived(selectedText(content, tokens, selection.range));
	const phraseWords = $derived(phrase.split(/\s+/).filter(Boolean));

	// --- Recording + scoring ------------------------------------------------
	type WordScore = FeedbackWord & { startMillis: number; durationMillis: number };
	type ShadowResult = {
		attemptId: string;
		pronScore: number;
		accuracyScore: number;
		fluencyScore: number;
		completenessScore: number;
		words: WordScore[];
		prosodyStatus: 'pending' | 'complete' | 'unavailable';
	};
	type Prosody = {
		paceRatio: number;
		rhythmScore: number;
		intonationScore: number;
		nativePitch?: number[];
		learnerPitch?: number[];
	};

	const recorder = createShadowRecorder();

	let phase = $state<'idle' | 'recording' | 'encoding' | 'scoring' | 'done' | 'error'>('idle');
	let errorKey = $state<string | null>(null);
	let result = $state<ShadowResult | null>(null);
	let prosody = $state<Prosody | null>(null);
	let pollTimer: ReturnType<typeof setTimeout> | undefined;
	let capTimer: ReturnType<typeof setTimeout> | undefined;

	// The finished "You" waveform (0..255 buckets @ 10 Hz) and its duration,
	// captured from the recorder once a take is encoded.
	let youPeaks = $state<number[]>([]);
	let youDurationMs = $state(0);
	let expandedWord = $state<string | null>(null);

	// Best-effort cleanup handle: the attempt id outlives `result` for the
	// teardown delete.
	let lastAttemptId: string | null = null;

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

		deleteRecording();
		errorKey = null;
		result = null;
		prosody = null;
		youPeaks = [];
		youDurationMs = 0;
		expandedWord = null;
		youAudioUrl = null;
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
		youPeaks = rec.peaks;
		youDurationMs = rec.durationMs;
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
			lastAttemptId = result.attemptId;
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
		deleteRecording();
		phase = 'idle';
		errorKey = null;
		result = null;
		prosody = null;
		youPeaks = [];
		youDurationMs = 0;
		expandedWord = null;
		youAudioUrl = null;
	}

	function pct(v: number): string {
		return `${Math.round(v)}%`;
	}

	// Best-effort: drop the learner's stored recording once the panel is done
	// with it. The R2 lifecycle rule is the backstop if this never lands.
	function deleteRecording() {
		if (!lastAttemptId) return;
		const id = lastAttemptId;
		lastAttemptId = null;
		void fetch(
			`/api/text/${encodeURIComponent(textId)}/shadow/${encodeURIComponent(id)}/audio`,
			{ method: 'DELETE', keepalive: true }
		).catch(() => {});
	}

	function onExit() {
		deleteRecording();
		selection.closeFocus();
	}

	$effect(() => {
		return () => {
			clearTimeout(pollTimer);
			clearTimeout(capTimer);
			recorder.cancel();
			selection.recording = false;
			deleteRecording();
		};
	});

	// "You" bars: live amplitude while recording; the finished envelope once a
	// take exists; a flat resting row before the first take.
	const youBars = $derived(
		phase === 'recording' && recorder.levels.length > 0
			? recorder.levels.map((rms) => 12 + Math.min(88, rms * 320))
			: youPeaks.length > 0
				? youPeaks.map((p) => Math.max(6, (p / 255) * 100))
				: Array.from({ length: 40 }, () => 16)
	);

	// --- Native clip (real audio + real peaks) ---------------------------
	type PlaybackWord = { surface: string; startMillis: number; endMillis: number };
	type Playback = {
		url: string;
		startMillis: number;
		endMillis: number;
		peaks: number[];
		words?: PlaybackWord[];
	};

	let audioEl: HTMLAudioElement | undefined = $state();
	let loadState = $state<'idle' | 'loading' | 'ready' | 'unavailable'>('idle');
	let startSec = 0;
	let endSec = 0;
	let nativePlaying = $state(false);
	let peaks = $state<number[]>([]);
	let nativeWords = $state<PlaybackWord[]>([]);
	let nativeWindowMs = $state(0);

	// --- "Play yours" (A/B against the native clip) ---------------------
	let youAudioEl: HTMLAudioElement | undefined = $state();
	let youAudioUrl = $state<string | null>(null);
	let youPlaying = $state(false);

	async function playYours() {
		if (!result) return;
		if (youPlaying) {
			youAudioEl?.pause();
			return;
		}
		if (!youAudioUrl) {
			try {
				const res = await fetch(
					`/api/text/${encodeURIComponent(textId)}/shadow/${encodeURIComponent(result.attemptId)}/audio`
				);
				if (!res.ok) return;
				youAudioUrl = ((await res.json()) as { url: string }).url;
			} catch {
				return;
			}
		}
		if (!youAudioEl || !youAudioUrl) return;
		if (youAudioEl.src !== youAudioUrl) youAudioEl.src = youAudioUrl;
		youAudioEl.currentTime = 0;
		try {
			await youAudioEl.play();
		} catch {
			/* ignore */
		}
	}

	const nativeBars = $derived(
		peaks.length > 0 ? peaks : Array.from({ length: 40 }, () => 60)
	);

	// Word tick positions (percent of the row width) for each waveform.
	const nativeTicks = $derived(
		nativeWindowMs > 0
			? nativeWords.map((w) => Math.min(100, Math.max(0, (w.startMillis / nativeWindowMs) * 100)))
			: []
	);
	const youTicks = $derived(
		youDurationMs > 0 && result
			? result.words
					.filter((w) => w.errorType !== 'insertion' && w.errorType !== 'omission' && w.durationMillis > 0)
					.map((w) => Math.min(100, Math.max(0, (w.startMillis / youDurationMs) * 100)))
			: []
	);

	// --- Rule-based feedback -------------------------------------------
	const missed = $derived(result ? (missedWords(result.words) as WordScore[]) : []);
	const focusSounds = $derived(result ? worstPhonemes(result.words) : []);
	const takeawayText = $derived.by(() => {
		if (!result) return '';
		const t = takeaway(result, prosody);
		const p = t.params;
		switch (t.key) {
			case 'shadowTakeawaySkipped':
				return m.shadowTakeawaySkipped({ words: (p.words as string[]).join(', ') });
			case 'shadowTakeawayPhoneme':
				return m.shadowTakeawayPhoneme({ sound: String(p.sound), count: Number(p.count) });
			case 'shadowTakeawayPace':
				return m.shadowTakeawayPace({
					dir: p.dir === 'faster' ? m.shadowDirFaster() : m.shadowDirSlower()
				});
			case 'shadowTakeawayPitch':
				return m.shadowTakeawayPitch();
			case 'shadowTakeawayRetry':
				return m.shadowTakeawayRetry({ word: String(p.word), score: Number(p.score) });
			default:
				return m.shadowTakeawaySolid({ score: Number(p.score) });
		}
	});

	// --- Pitch overlay ------------------------------------------------
	const pitchPaths = $derived.by(() => {
		const n = prosody?.nativePitch ?? [];
		const l = prosody?.learnerPitch ?? [];
		if (n.length < 2 || l.length < 2) return null;
		const all = [...n, ...l];
		let lo = Math.min(...all);
		let hi = Math.max(...all);
		if (hi - lo < 1) {
			lo -= 1;
			hi += 1;
		}
		const toPath = (c: number[]) =>
			c
				.map((v, i) => {
					const x = (i / (c.length - 1)) * 100;
					const y = 38 - ((v - lo) / (hi - lo)) * 36;
					return `${x.toFixed(2)},${y.toFixed(2)}`;
				})
				.join(' ');
		return { native: toPath(n), learner: toPath(l) };
	});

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
			nativeWords = data.words ?? [];
			nativeWindowMs = data.endMillis - data.startMillis;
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
	<button type="button" class="exit" onclick={onExit}>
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
	<audio
		bind:this={youAudioEl}
		preload="none"
		onplay={() => (youPlaying = true)}
		onpause={() => (youPlaying = false)}
		onended={() => (youPlaying = false)}
	></audio>

	<div class="stack">
		<p class="wlabel">{m.shadowNativeVsYou()}</p>
		<div class="row">
			<span class="rlabel native">{m.shadowNativeLabel()}</span>
			<span class="wave" aria-hidden="true">
				<span class="bars">
					{#each nativeBars as h, i (i)}
						<span class="bar native" style="height: {Math.max(6, (h / 255) * 100)}%"></span>
					{/each}
				</span>
				{#each nativeTicks as t, i (i)}
					<span class="tick native" style="left: {t}%"></span>
				{/each}
			</span>
		</div>
		<div class="row">
			<span class="rlabel you">{m.shadowYouLabel()}</span>
			<span class="wave" class:live={recording} aria-hidden="true">
				<span class="bars">
					{#each youBars as h, i (i)}
						<span class="bar you" style="height: {h}%"></span>
					{/each}
				</span>
				{#each youTicks as t, i (i)}
					<span class="tick you" style="left: {t}%"></span>
				{/each}
			</span>
		</div>
	</div>

	{#if pitchPaths}
		<div class="pitch">
			<span class="rlabel native">{m.shadowPitchLabel()}</span>
			<svg viewBox="0 0 100 40" preserveAspectRatio="none" aria-hidden="true">
				<polyline points={pitchPaths.native} class="pline native" />
				<polyline points={pitchPaths.learner} class="pline you" />
			</svg>
		</div>
	{/if}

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
		{#if result}
			<button
				type="button"
				class="yoursbtn"
				class:on={youPlaying}
				onclick={playYours}
				disabled={recording}
			>
				{youPlaying ? '❚❚' : '▶'} {m.shadowPlayYours()}
			</button>
		{/if}
		<span class="hint">{hintText}</span>
	</div>

	{#if phase === 'error'}
		<p class="stats err">
			{errorKey}
			<button type="button" class="retry" onclick={retry}>{m.shadowRetry()}</button>
		</p>
	{:else if result}
		<div class="panel">
			<p class="takeaway">
				<span class="tklabel">{m.shadowTakeawayLabel()}</span>
				{takeawayText}
			</p>

			{#if prosody}
				<p class="stats">
					{m.shadowStats({
						pace: `${prosody.paceRatio.toFixed(2)}×`,
						match: pct(prosody.rhythmScore)
					})}{#if prosody.intonationScore > 0}
						· {m.shadowIntonationSuffix({ match: pct(prosody.intonationScore) })}{/if}
				</p>
			{:else if result.prosodyStatus === 'pending'}
				<p class="stats muted">{m.shadowProsodyPending()}</p>
			{/if}

			{#if focusSounds.length > 0}
				<div class="chiprow">
					<span class="clabel">{m.shadowFocusSoundsLabel()}</span>
					{#each focusSounds as f (f.phoneme)}
						<span class="chip"><b>{f.phoneme}</b> {Math.round(f.avg)}</span>
					{/each}
				</div>
			{/if}

			{#if missed.length > 0}
				<div class="missed">
					<span class="clabel">{m.shadowMissedLabel()}</span>
					{#each missed as w, i (w.surface + i)}
						<button
							type="button"
							class="mrow"
							class:open={expandedWord === w.surface}
							onclick={() =>
								(expandedWord = expandedWord === w.surface ? null : w.surface)}
						>
							<span class="msurface">{w.surface}</span>
							<span class="mscore {scoreClass(w.accuracyScore)}">{pct(w.accuracyScore)}</span>
							{#if w.errorType !== 'none'}<span class="merr">{w.errorType}</span>{/if}
						</button>
						{#if expandedWord === w.surface && w.phonemes && w.phonemes.length > 0}
							<span class="phbars">
								{#each w.phonemes as p, j (j)}
									<span class="phbar" title="{p.phoneme} {pct(p.accuracyScore)}">
										<span
											class="phfill {scoreClass(p.accuracyScore)}"
											style="height: {Math.max(6, Math.min(100, p.accuracyScore))}%"
										></span>
										<span class="phsym">{p.phoneme}</span>
									</span>
								{/each}
							</span>
						{/if}
					{/each}
				</div>
			{/if}
		</div>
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

	.wlabel {
		margin: 0 0 2px;
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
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

	.wave {
		position: relative;
		flex: 1 1 auto;
		height: 34px;
	}

	.bars {
		display: flex;
		align-items: flex-end;
		gap: 2px;
		height: 100%;
	}

	.tick {
		position: absolute;
		top: -3px;
		bottom: -3px;
		width: 1px;
		transform: translateX(-0.5px);
	}

	.tick.native {
		background: color-mix(in srgb, var(--sub-color) 55%, transparent);
	}

	.tick.you {
		background: color-mix(in srgb, var(--tier-learning) 60%, transparent);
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

	.wave.live .bar.you {
		opacity: 1;
	}

	.pitch {
		display: flex;
		align-items: center;
		gap: 14px;
		width: 520px;
		max-width: 100%;
	}

	.pitch svg {
		flex: 1 1 auto;
		height: 44px;
		overflow: visible;
	}

	.pline {
		fill: none;
		stroke-width: 1.4;
		vector-effect: non-scaling-stroke;
		stroke-linecap: round;
		stroke-linejoin: round;
	}

	.pline.native {
		stroke: var(--sub-color);
	}

	.pline.you {
		stroke: var(--tier-learning);
		stroke-dasharray: 3 2;
	}

	.ctrls {
		display: flex;
		align-items: center;
		gap: 18px;
	}

	.yoursbtn {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		height: 34px;
		padding: 0 14px;
		border-radius: 999px;
		border: 1px solid var(--tier-learning);
		background: none;
		color: var(--tier-learning);
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		cursor: pointer;
	}

	.yoursbtn.on {
		background: color-mix(in srgb, var(--tier-learning) 14%, transparent);
	}

	.yoursbtn:disabled {
		opacity: 0.5;
		cursor: not-allowed;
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

	.panel {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 14px;
		width: 520px;
		max-width: 100%;
	}

	.takeaway {
		margin: 0;
		max-width: 460px;
		text-align: center;
		font-family: var(--font-display);
		font-size: 16px;
		line-height: 1.45;
		color: var(--text-color);
	}

	.tklabel {
		display: block;
		margin-bottom: 4px;
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.chiprow,
	.missed {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: center;
		gap: 8px;
		width: 100%;
	}

	.missed {
		flex-direction: column;
		gap: 4px;
	}

	.clabel {
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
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

	.mrow {
		display: flex;
		align-items: baseline;
		gap: 10px;
		border: none;
		background: none;
		cursor: pointer;
		padding: 3px 6px;
		border-radius: 6px;
		font-family: var(--font-mono);
	}

	.mrow.open {
		background: color-mix(in srgb, var(--sub-color) 12%, transparent);
	}

	.msurface {
		font-family: var(--font-display);
		font-size: 15px;
		color: var(--text-color);
	}

	.mscore {
		font-size: 10px;
		letter-spacing: 0.04em;
	}

	.mscore.good {
		color: var(--text-color);
	}
	.mscore.fair {
		color: var(--tier-learning);
	}
	.mscore.poor {
		color: var(--error-color);
	}

	.merr {
		font-size: 9px;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.phbars {
		display: flex;
		align-items: flex-end;
		gap: 4px;
		height: 46px;
		padding: 2px 6px 0;
	}

	.phbar {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: flex-end;
		gap: 2px;
		height: 100%;
		width: 20px;
	}

	.phfill {
		width: 6px;
		border-radius: 1px;
		background: var(--sub-color);
	}

	.phfill.good {
		background: var(--text-color);
	}
	.phfill.fair {
		background: var(--tier-learning);
	}
	.phfill.poor {
		background: var(--error-color);
	}

	.phsym {
		font-family: var(--font-mono);
		font-size: 8px;
		color: var(--sub-color);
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
	.yoursbtn:focus-visible,
	.mrow:focus-visible,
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
