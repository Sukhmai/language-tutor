<script lang="ts">
	import HoverToken from '$lib/HoverToken.svelte';
	import { buildSegments } from '$lib/segments';
	import { scoreClass, type WordScore } from '$lib/shadowFeedback';
	import { getTextContext } from '$lib/textContext';

	// The shadowed line with each word tinted by its accuracy. Scored words
	// (insertions dropped) are index-aligned to the whitespace-split phrase;
	// the parent element owns typography. The line is the token range of the
	// page's text, so every word keeps its hover card; `text` is the plain
	// fallback when no range is given or the tokens aren't available.
	let {
		tokenStart,
		tokenEnd,
		text,
		words
	}: { tokenStart?: number; tokenEnd?: number; text: string; words: WordScore[] } = $props();

	const context = getTextContext();
	const slice = $derived(
		tokenStart !== undefined && tokenEnd !== undefined ? (context?.slice(tokenStart, tokenEnd) ?? null) : null
	);

	// Each whitespace-delimited word as renderable segments: tokens finer than
	// a word (a trailing comma is its own token) stay inside their word's tint.
	const phraseWords = $derived.by(() => {
		if (!slice) {
			return text
				.split(/\s+/)
				.filter(Boolean)
				.map((word) => ({ word, segments: null }));
		}
		return [...slice.content.matchAll(/\S+/g)].map((match) => {
			const at = match.index;
			const end = at + match[0].length;
			const inside = slice.tokens
				.filter((t) => t.start >= at && t.start < end)
				.map((t) => ({ ...t, start: t.start - at, end: t.end - at }));
			return { word: match[0], segments: buildSegments(match[0], inside) };
		});
	});
	const scored = $derived(words.filter((w) => w.errorType !== 'insertion'));
</script>

{#if scored.length > 0}
	{#each phraseWords as w, i (i)}
		{@const ws = scored[i]}
		<span class="w {ws ? scoreClass(ws.accuracyScore) : ''}" class:missed={ws?.errorType === 'omission'}
			>{#if w.segments && context}{#each w.segments as segment, k (k)}{#if segment.type === 'token'}<HoverToken
							token={segment.token}
							textId={context.textId}
							savedSenses={context.savedSenses}
						/>{:else}{segment.text}{/if}{/each}{:else}{w.word}{/if}</span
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
