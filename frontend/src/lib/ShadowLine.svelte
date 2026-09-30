<script lang="ts">
	import { scoreClass, type WordScore } from '$lib/shadowFeedback';

	// The shadowed line with each word tinted by its accuracy. Scored words
	// (insertions dropped) are index-aligned to the whitespace-split phrase;
	// the parent element owns typography.
	let { text, words }: { text: string; words: WordScore[] } = $props();

	const phraseWords = $derived(text.split(/\s+/).filter(Boolean));
	const scored = $derived(words.filter((w) => w.errorType !== 'insertion'));
</script>

{#if scored.length > 0}
	{#each phraseWords as w, i (i)}
		{@const ws = scored[i]}
		<span class="w {ws ? scoreClass(ws.accuracyScore) : ''}" class:missed={ws?.errorType === 'omission'}
			>{w}</span
		>{' '}
	{/each}
{:else}
	{text}
{/if}

<style>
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
</style>
