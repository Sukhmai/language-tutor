<script lang="ts">
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import AudioContextPlayer from '$lib/AudioContextPlayer.svelte';
	import ExitControl from '$lib/ExitControl.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, selectedText } from '$lib/selection.svelte';
	import { createShadowRecorder } from '$lib/shadowRecorder.svelte';
	import { captureAnalytics } from '$lib/analytics';
	import {
		weakPhonemes,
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
	let nativePeaks = $state<number[]>([]);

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
			captureAnalytics('pronunciation attempt failed', {
				text_id: textId,
				reason: started.reason === 'denied' ? 'microphone_denied' : 'unsupported'
			});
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
			captureAnalytics('pronunciation attempt failed', { text_id: textId, reason: rec.reason });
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
				captureAnalytics('pronunciation attempt failed', {
					text_id: textId,
					reason: res.status === 422 ? 'no_speech' : 'scoring_error'
				});
				return;
			}
			result = (await res.json()) as ShadowResult;
			lastAttemptId = result.attemptId;
			phase = 'done';
			if (result.prosodyStatus === 'pending') pollProsody(result.attemptId, 0);
		} catch {
			phase = 'error';
			errorKey = m.shadowAssessFailed();
			captureAnalytics('pronunciation attempt failed', { text_id: textId, reason: 'network_error' });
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

	// Word tick positions (percent of the row width) for the learner waveform.
	const youTicks = $derived(
		youDurationMs > 0 && result
			? result.words
					.filter((w) => w.errorType !== 'insertion' && w.errorType !== 'omission' && w.durationMillis > 0)
					.map((w) => Math.min(100, Math.max(0, (w.startMillis / youDurationMs) * 100)))
			: []
	);

	// --- Rule-based feedback -------------------------------------------
	const missed = $derived(result ? (missedWords(result.words) as WordScore[]) : []);
	const focusSounds = $derived(result ? weakPhonemes(result.words) : []);

	// The native player owns playback; this lightweight parallel fetch gives the
	// comparison chart the same stored waveform, aligned to the learner take.
	$effect(() => {
		const range = selection.range;
		nativePeaks = [];
		if (!range) return;
		let cancelled = false;
		void fetch(
			`/api/text/${encodeURIComponent(textId)}/audio?start=${range.lo}&end=${range.hi}`
		)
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

	function resample(source: number[], size = 64): number[] {
		if (source.length === 0) return Array.from({ length: size }, () => 0);
		return Array.from({ length: size }, (_, i) => {
			const start = Math.floor((i * source.length) / size);
			const end = Math.max(start + 1, Math.floor(((i + 1) * source.length) / size));
			return Math.max(...source.slice(start, end));
		});
	}

	const nativeBars = $derived(resample(nativePeaks));
	const comparisonYouBars = $derived(resample(youBars.map((h) => h * 2.55)));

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
	<div class="hrow">
		<p class="eyebrow">{m.shadowEyebrow()}</p>
		<ExitControl label={m.exitLabel()} onclick={onExit} />
	</div>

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
		bind:this={youAudioEl}
		preload="none"
		onplay={() => (youPlaying = true)}
		onpause={() => (youPlaying = false)}
		onended={() => (youPlaying = false)}
	></audio>

	<div class="stack">
		<div class="compare-heading">
			<p class="wlabel">{m.shadowNativeVsYou()}</p>
			<span class="legend"><i class="native-swatch"></i>{m.shadowNativeLabel()}</span>
			<span class="legend"><i class="you-swatch"></i>{m.shadowYouLabel()}</span>
			<span class="legend"><i class="break-swatch"></i>{m.shadowWordBoundaries()}</span>
		</div>
		{#if selection.range}
			<div class="native-player">
				<AudioContextPlayer
					{textId}
					tokenStart={selection.range.lo}
					tokenEnd={selection.range.hi}
				/>
			</div>
		{/if}
		<div class="comparison" class:live={recording} aria-label={m.shadowNativeVsYou()}>
			<span class="overlay-bars native-bars" aria-hidden="true">
				{#each nativeBars as h, i (i)}
					<span class="bar native" style="height: {Math.max(4, (h / 255) * 100)}%"></span>
				{/each}
			</span>
			<span class="overlay-bars you-bars" aria-hidden="true">
				{#each comparisonYouBars as h, i (i)}
					<span class="bar you" style="height: {Math.max(4, (h / 255) * 100)}%"></span>
				{/each}
			</span>
			{#each youTicks as t, i (i)}
				<span class="tick" style="left: {t}%"></span>
					{/each}
		</div>
	</div>

	{#if pitchPaths}
		<div class="pitch">
			<div class="pitch-heading">
				<span class="rlabel native">{m.shadowPitchLabel()}</span>
				<span class="legend"><i class="native-swatch"></i>{m.shadowNativeLabel()}</span>
				<span class="legend"><i class="you-swatch"></i>{m.shadowYouLabel()}</span>
			</div>
			<svg viewBox="0 0 100 40" preserveAspectRatio="none" aria-hidden="true">
				<polyline points={pitchPaths.native} class="pline native" />
				<polyline points={pitchPaths.learner} class="pline you" />
			</svg>
		</div>
	{/if}

	<div class="ctrls">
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
			<div class="score-grid" aria-label={m.shadowAzureScoresLabel()}>
				<div class="score-row primary-scores">
					<span class="score-bubble"><b>{pct(result.pronScore)}</b><small>{m.shadowScorePronunciation()}</small></span>
					<span class="score-bubble"><b>{pct(result.accuracyScore)}</b><small>{m.shadowScoreAccuracy()}</small></span>
					<span class="score-bubble"><b>{pct(result.fluencyScore)}</b><small>{m.shadowScoreFluency()}</small></span>
					<span class="score-bubble"><b>{pct(result.completenessScore)}</b><small>{m.shadowScoreCompleteness()}</small></span>
				</div>
				{#if prosody}
					<div class="score-row prosody-scores">
					<span class="score-bubble"><b>{prosody.paceRatio.toFixed(2)}×</b><small>{m.shadowScorePace()}</small></span>
					<span class="score-bubble"><b>{pct(prosody.rhythmScore)}</b><small>{m.shadowScoreRhythm()}</small></span>
					{#if prosody.intonationScore > 0}<span class="score-bubble"><b>{pct(prosody.intonationScore)}</b><small>{m.shadowScoreIntonation()}</small></span>{/if}
					</div>
				{/if}
			</div>

			{#if !prosody && result.prosodyStatus === 'pending'}
				<p class="stats muted">{m.shadowProsodyPending()}</p>
			{/if}

			<div class="diagnostic" class:clear={missed.length === 0}>
				<span class="clabel">{m.shadowMissedWords({ count: missed.length })}</span>
				{#if missed.length > 0}
					<div class="chiprow">
						{#each missed as w, i (w.surface + i)}
						<button
							type="button"
							class="mrow"
							class:open={expandedWord === w.surface}
							aria-expanded={expandedWord === w.surface}
							onclick={() =>
								(expandedWord = expandedWord === w.surface ? null : w.surface)}
						>
							<span class="msurface">{w.surface}</span>
							<span class="mscore {scoreClass(w.accuracyScore)}">{pct(w.accuracyScore)}</span>
							{#if w.errorType !== 'none'}<span class="merr">{w.errorType}</span>{/if}
							<span class="expand" aria-hidden="true">{expandedWord === w.surface ? '−' : '+'}</span>
						</button>
						{#if expandedWord === w.surface && w.phonemes && w.phonemes.length > 0}
							<div class="phbars">
								<div class="phchart-head">
									<span>{m.shadowPhonemeAccuracy()}</span>
									<span>0–100%</span>
								</div>
								<div class="phchart-bars">
									{#each w.phonemes as p, j (j)}
										<span class="phbar" title="{p.phoneme} {pct(p.accuracyScore)}">
											<span class="phbar-fillzone"><span class="phfill {scoreClass(p.accuracyScore)}" style="height: {Math.max(6, Math.min(100, p.accuracyScore))}%"></span></span>
											<span class="phsym">{p.phoneme}</span>
											<span class="phvalue">{pct(p.accuracyScore)}</span>
										</span>
									{/each}
								</div>
							</div>
						{/if}
						{/each}
					</div>
				{/if}
			</div>

			<div class="diagnostic" class:clear={focusSounds.length === 0}>
				<span class="clabel">{m.shadowMissedPhonemes({ count: focusSounds.length })}</span>
				{#if focusSounds.length > 0}
					<div class="chiprow">
						{#each focusSounds as f (f.phoneme)}
							<span class="chip"><b>{f.phoneme}</b> {Math.round(f.avg)}% · {f.count}×</span>
						{/each}
					</div>
				{/if}
			</div>
		</div>
	{/if}
</div>

<style>
	.takeover {
		position: fixed;
		top: 0;
		bottom: 0;
		/* Above the mobile bottom nav / top bar (z-index 40 / 25) -- a modal
		   takeover must cover the app chrome, not sit level with it. */
		z-index: 50;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 16px;
		padding: 24px 36px;
		background: var(--bg-color);
		animation: sel-take-in 180ms ease;
	}

	@media (max-width: 700px) {
		.takeover {
			bottom: auto;
			height: 100dvh;
			padding: calc(24px + env(safe-area-inset-top, 0)) 16px
				calc(24px + env(safe-area-inset-bottom, 0));
		}
	}

	.hrow {
		position: absolute;
		top: 0;
		left: 0;
		right: 0;
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 12px;
		padding: 22px 40px 18px;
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
		max-width: 920px;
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
		width: min(1080px, 100%);
		max-width: 100%;
	}

	.compare-heading,
	.pitch-heading {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 8px 14px;
	}

	.wlabel {
		margin: 0 0 2px;
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.rlabel {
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

	.native-player {
		display: flex;
		flex-direction: column;
		gap: 8px;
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
	.legend .break-swatch { width: 1px; height: 11px; background: var(--text-color); opacity: .6; }

	.comparison {
		position: relative;
		height: 46px;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.overlay-bars {
		position: absolute;
		inset: 4px 0;
		display: flex;
		align-items: flex-end;
		gap: 2px;
	}

	.tick {
		position: absolute;
		top: -3px;
		bottom: -3px;
		width: 1px;
		transform: translateX(-0.5px);
	}

	.tick { background: color-mix(in srgb, var(--text-color) 65%, transparent); }

	.bar {
		flex: 1 1 0;
		border-radius: 1px;
	}

	.bar.you {
		background: var(--tier-learning);
		opacity: 0.68;
		transition: height 90ms linear;
	}

	.bar.native { background: var(--main-color); opacity: .52; }

	.comparison.live .bar.you {
		opacity: 1;
	}

	.pitch {
		width: min(1080px, 100%);
		max-width: 100%;
	}

	.pitch svg {
		display: block;
		width: 100%;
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
		width: min(1080px, 100%);
		max-width: 100%;
	}

	.score-grid {
		display: flex;
		flex-direction: column;
		align-items: center;
		width: 100%;
		gap: 7px;
	}

	.score-row {
		display: flex;
		justify-content: center;
		flex-wrap: wrap;
		gap: 7px;
	}

	.score-bubble {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		min-width: 78px;
		height: 54px;
		padding: 0 10px;
		border: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
		border-radius: 999px;
	}

	.score-bubble b {
		font-family: var(--font-display);
		font-size: 17px;
		font-weight: 500;
		line-height: 1;
		color: var(--text-color);
	}

	.score-bubble small {
		margin-top: 5px;
		font-family: var(--font-mono);
		font-size: 8px;
		letter-spacing: .04em;
		color: var(--sub-color);
	}

	.diagnostic {
		display: flex;
		flex-direction: column;
		flex-wrap: wrap;
		align-items: center;
		justify-content: center;
		gap: 6px;
		width: min(520px, 100%);
		padding: 10px 14px;
		border: 1px solid color-mix(in srgb, var(--error-color) 48%, transparent);
		border-radius: 6px;
		background: color-mix(in srgb, var(--error-color) 6%, transparent);
	}

	.diagnostic.clear {
		width: min(520px, 100%);
		min-width: 0;
		border: 1px solid color-mix(in srgb, var(--main-color) 62%, transparent);
		border-radius: 6px;
		background: color-mix(in srgb, var(--main-color) 10%, transparent);
	}

	.diagnostic.clear .clabel {
		color: var(--main-color);
	}

	.diagnostic:not(.clear) .clabel {
		color: var(--error-color);
	}

	.chiprow {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: center;
		gap: 6px;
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
		border: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
		background: color-mix(in srgb, var(--bg-color) 88%, transparent);
		cursor: pointer;
		padding: 5px 8px;
		border-radius: 4px;
		font-family: var(--font-mono);
	}

	.mrow.open {
		border-color: var(--main-color);
		background: color-mix(in srgb, var(--main-color) 10%, transparent);
	}

	.mrow:hover {
		border-color: var(--main-color);
	}

	.expand {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 14px;
		height: 14px;
		border: 1px solid currentColor;
		border-radius: 999px;
		font-size: 11px;
		line-height: 1;
		color: var(--main-color);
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
		width: min(100%, 340px);
		padding: 8px 10px 9px;
		border: 1px solid color-mix(in srgb, var(--sub-color) 45%, transparent);
		border-radius: 4px;
		background: color-mix(in srgb, var(--bg-color) 82%, transparent);
	}

	.phchart-head {
		display: flex;
		justify-content: space-between;
		margin-bottom: 7px;
		font-family: var(--font-mono);
		font-size: 8px;
		letter-spacing: .06em;
		color: var(--sub-color);
	}

	.phchart-bars {
		display: flex;
		align-items: flex-end;
		gap: 5px;
	}

	.phbar {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 2px;
		width: 28px;
	}

	.phbar-fillzone {
		display: flex;
		align-items: flex-end;
		height: 48px;
		width: 100%;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 45%, transparent);
	}

	.phfill {
		width: 100%;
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

	.phvalue {
		font-family: var(--font-mono);
		font-size: 8px;
		color: var(--text-color);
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
