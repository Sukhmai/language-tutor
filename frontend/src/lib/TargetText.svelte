<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import HoverToken from '$lib/HoverToken.svelte';
	import { buildSegments } from '$lib/segments';
	import { getTextContext, type TextSlice } from '$lib/textContext';
	import type { StageControl } from '$lib/readerUi.svelte';

	// The way to render any piece of analyzed text. Name the token range to
	// show; hover cards, saving and the shared saved-word state come from the
	// page's TextContext, so a new surface never fetches or wires them itself.
	//
	// Renders inline fragments with no wrapper element (the parent owns
	// typography), and no whitespace between the pieces: the gaps between
	// tokens are real text, and stray template whitespace would double them.
	let {
		tokenStart,
		tokenEnd,
		source,
		hoverable = true,
		slots = {},
		styleFor,
		stage,
		fallback = ''
	}: {
		/** The token range of the page's text to show (omit when passing `source`). */
		tokenStart?: number;
		tokenEnd?: number;
		/**
		 * Text that is not part of the page's stored text, e.g. the learner's own
		 * sentence: tokens with offsets into `content`. Hover cards are read-only,
		 * since there is no stored text to save or inspect against.
		 */
		source?: TextSlice;
		/** False renders plain text, e.g. a prompt whose meaning is the question being asked. */
		hoverable?: boolean;
		/** Replaces specific tokens (by position) with custom content, e.g. a cloze blank. */
		slots?: Record<number, Snippet<[Token]>>;
		/** Inline style per token, e.g. to emphasize the word being asked about. */
		styleFor?: (token: Token) => string | undefined;
		stage?: StageControl;
		/** Shown when the text has no tokens (analysis pending, load failed). */
		fallback?: string | Snippet;
	} = $props();

	// Nothing is saved against text that has no stored row.
	const NO_SAVED: Record<string, string> = {};

	const context = getTextContext();
	const slice = $derived(
		source ??
			(tokenStart !== undefined && tokenEnd !== undefined ? (context?.slice(tokenStart, tokenEnd) ?? null) : null)
	);
	const segments = $derived(slice ? buildSegments(slice.content, slice.tokens) : []);
</script>

{#if slice && (source || context)}{#each segments as segment, i (i)}{#if segment.type === 'token'}{@const token = segment.token}{@const style = styleFor?.(token)}{#if slots[token.position]}{@render slots[token.position](token)}{:else if hoverable}<HoverToken
					{token}
					textId={context?.textId ?? ''}
					savedSenses={source ? NO_SAVED : (context?.savedSenses ?? NO_SAVED)}
					readonly={!!source}
					{stage}
					markStyle={style ?? ''}
				/>{:else if style}<span {style}>{token.surface}</span>{:else}{token.surface}{/if}{:else}{segment.text}{/if}{/each}{:else if typeof fallback === 'string'}{fallback}{:else}{@render fallback()}{/if}
