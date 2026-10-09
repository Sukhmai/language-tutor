<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import { missedWords, scoreClass, weakPhonemes } from '$lib/shadowFeedback';
	import type { ShadowProsody, ShadowResult, ShadowWordScore } from '$lib/shadowScoring';

	// The full diagnostic readout for one scored shadowing take: the Azure
	// scores, prosody once it lands, missed words (expandable to per-phoneme
	// bars) and weak sounds. Shared by the reader takeover and the video
	// practice card so both show the same feedback.
	let { result, prosody }: { result: ShadowResult; prosody: ShadowProsody | null } = $props();

	let expandedWord = $state<string | null>(null);

	const missed = $derived(missedWords(result.words) as ShadowWordScore[]);
	const focusSounds = $derived(weakPhonemes(result.words));

	function pct(v: number): string {
		return `${Math.round(v)}%`;
	}
</script>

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

<style>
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
		border-radius: var(--radius-pill);
	}

	.score-bubble b {
		font-family: var(--font-display);
		font-size: var(--text-title-sm);
		font-weight: 500;
		line-height: 1;
		color: var(--text-color);
	}

	.score-bubble small {
		margin-top: 5px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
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
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--error-color) 6%, transparent);
	}

	.diagnostic.clear {
		width: min(520px, 100%);
		min-width: 0;
		border: 1px solid color-mix(in srgb, var(--main-color) 62%, transparent);
		border-radius: var(--radius-sm);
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
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.chip {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-pill);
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
		border-radius: var(--radius-sm);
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
		border-radius: var(--radius-pill);
		font-size: var(--text-label-md);
		line-height: 1;
		color: var(--main-color);
	}

	.msurface {
		font-family: var(--font-display);
		font-size: var(--text-body);
		color: var(--text-color);
	}

	.mscore {
		font-size: var(--text-label-sm);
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
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.phbars {
		width: min(100%, 340px);
		padding: 8px 10px 9px;
		border: 1px solid color-mix(in srgb, var(--sub-color) 45%, transparent);
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--bg-color) 82%, transparent);
	}

	.phchart-head {
		display: flex;
		justify-content: space-between;
		margin-bottom: 7px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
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
		border-radius: var(--radius-xs);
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
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.phvalue {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--text-color);
	}

	.stats {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.stats.muted {
		opacity: 0.7;
	}

	.mrow:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}
</style>
