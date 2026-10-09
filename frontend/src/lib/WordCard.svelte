<script lang="ts">
	import type { Snippet } from 'svelte';
	import { m } from '$lib/paraglide/messages.js';

	// Presentational core shared by HoverToken's reading-view popup and the
	// vocab dashboard's word list: a default (sentence-free) translation,
	// alt senses, and a frequency bar. Deliberately carries no POS/gloss
	// chips -- those come from a token's sentence context (spaCy tags a
	// specific occurrence, not a bare lemma) and don't apply to a saved
	// word in general. HoverToken renders its own chips as children;
	// callers with nothing occurrence-specific to show (the dashboard) can
	// omit children entirely.
	let {
		lemma,
		translation,
		altTranslations = [],
		frequencyRank,
		children
	}: {
		lemma: string;
		translation: string;
		altTranslations?: string[];
		frequencyRank: number;
		children?: Snippet;
	} = $props();

	// Rank 1 = most frequent lexeme. Word frequency is long-tailed, so scale
	// the bar logarithmically against the size of the seeded lexeme list
	// (currently about 63k entries) rather than linearly --
	// otherwise nearly every real-world word crowds into a sliver near zero.
	//
	// A pure log ratio compresses evenly per order of magnitude, so e.g.
	// rank 15 vs. rank 185 -- both words any learner already knows -- look
	// nearly as different as rank 5000 vs. 50000. RANK_GAMMA reshapes the
	// curve (same idea as gamma correction for perceived brightness/
	// loudness) to keep familiar words reading as clearly full without
	// changing their relative order -- rarer still always fills less.
	const MAX_FREQUENCY_RANK = 65000;
	const RANK_GAMMA = 0.5;
	const rankRatio = $derived(
		frequencyRank > 0
			? Math.max(0, 1 - Math.log(frequencyRank) / Math.log(MAX_FREQUENCY_RANK)) ** RANK_GAMMA
			: 0
	);
</script>

{#if translation}
	<p class="lemma">{translation}</p>
{:else}
	<p class="lemma lemma-muted">{lemma}</p>
{/if}
{#if altTranslations.length > 0}
	<p class="alt-senses">{m.alsoLabel()}: {altTranslations.join(', ')}</p>
{/if}
{@render children?.()}
{#if frequencyRank > 0}
	<div class="freq" title={`rank ${frequencyRank} of known lexemes`}>
		<span class="freq-track">
			<span class="freq-fill" style={`width: ${rankRatio * 100}%`}></span>
		</span>
		<span class="freq-label">#{frequencyRank}</span>
	</div>
{/if}

<style>
	.lemma {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-title-sm);
		color: var(--text-color);
	}

	.lemma-muted {
		color: var(--sub-color);
	}

	.alt-senses {
		margin: 0.15rem 0 0;
		font-size: var(--text-body-sm);
		color: var(--sub-color);
	}

	.freq {
		margin-top: 0.5rem;
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	.freq-track {
		flex: 1;
		height: 4px;
		background: color-mix(in srgb, var(--text-color) 15%, transparent);
		border-radius: var(--radius-xs);
		overflow: hidden;
	}

	.freq-fill {
		display: block;
		height: 100%;
		background: var(--main-color);
	}

	.freq-label {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
		white-space: nowrap;
	}
</style>
