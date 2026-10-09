<script lang="ts">
	import type { Snippet } from 'svelte';
	import TierGlyph from '$lib/practice/TierGlyph.svelte';
	import { passageColorVar } from '$lib/passageColor';

	// The one inline treatment for a learner's word anywhere outside the
	// reader: italic lemma, optional gloss and tier bars, linking to the
	// word's /vocab/[id] page whenever it has one. It fills its container;
	// callers own the row layout around it, this owns only how the word
	// itself reads. A word with no userWordId renders the same, unlinked.
	let {
		lemma,
		userWordId = '',
		gloss = '',
		tier = '',
		tierGainedToday = false,
		tierMissed = false,
		textId,
		tone = 'default',
		trailing
	}: {
		lemma: string;
		userWordId?: string;
		gloss?: string;
		tier?: string;
		tierGainedToday?: boolean;
		tierMissed?: boolean;
		// Source passage, for the passage-colour square. Omit for no square.
		textId?: string;
		// right/missed recolour the lemma; missed also adds a wavy underline --
		// a hue-independent cue that carries for red-green colour-blindness.
		tone?: 'default' | 'right' | 'missed';
		trailing?: Snippet;
	} = $props();

	const href = $derived(userWordId ? `/vocab/${encodeURIComponent(userWordId)}` : undefined);
</script>

<svelte:element
	this={href ? 'a' : 'span'}
	{href}
	class="vocab-word"
	class:linked={!!href}
	class:right={tone === 'right'}
	class:missed={tone === 'missed'}
>
	{#if textId !== undefined}
		<i class="passage" style={`background:var(${passageColorVar(textId)})`} aria-hidden="true"></i>
	{/if}
	<span class="lemma">{lemma}</span>
	{#if gloss}
		<span class="gloss">{gloss}</span>
	{/if}
	{#if href}
		<span class="go" aria-hidden="true">↗</span>
	{/if}
	{#if tier}
		<span class="tier"><TierGlyph {tier} gainedToday={tierGainedToday} missed={tierMissed} /></span>
	{/if}
	{#if trailing}
		<span class="trailing">{@render trailing()}</span>
	{/if}
</svelte:element>

<style>
	/* Fills its cell so tier/trailing sit flush right, like a ledger column. */
	.vocab-word {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		min-width: 0;
		width: 100%;
		color: var(--text-color);
		text-decoration: none;
	}

	.passage {
		width: 7px;
		height: 7px;
		flex: none;
		border-radius: var(--radius-xs);
	}

	.lemma {
		min-width: 0;
		overflow: hidden;
		font-family: var(--font-body);
		font-style: italic;
		font-size: var(--text-body);
		text-overflow: ellipsis;
		white-space: nowrap;
		text-decoration-thickness: 1px;
		text-underline-offset: 3px;
	}

	/* The gloss gives up width well before the lemma does. */
	.gloss {
		flex-shrink: 4;
		min-width: 0;
		overflow: hidden;
		font-size: var(--text-body-md);
		color: var(--sub-color);
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.right .lemma {
		color: var(--success-color);
	}

	.missed .lemma {
		color: var(--error-color);
		text-decoration: underline wavy var(--error-color);
		text-underline-offset: 2px;
	}

	/* Reserved width so the arrow fading in never shifts the tier/trailing. */
	.go {
		flex: none;
		width: 0.6rem;
		margin-left: -0.3rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--main-color);
		opacity: 0;
		transition: opacity 120ms ease;
	}

	.tier,
	.trailing {
		display: inline-flex;
		flex: none;
		margin-left: auto;
	}

	.tier + .trailing {
		margin-left: 0;
	}

	.linked:hover .lemma,
	.linked:focus-visible .lemma {
		text-decoration-line: underline;
		text-decoration-color: var(--main-color);
	}

	.linked:hover .go,
	.linked:focus-visible .go {
		opacity: 1;
	}

	.linked:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
		border-radius: var(--radius-xs);
	}
</style>
