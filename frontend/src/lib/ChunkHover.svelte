<script lang="ts">
	// A native-language chunk that stands for several words of the video. The
	// span shows the translated text; hovering opens a card with the full
	// original phrase. Single-word chunks use HoverToken instead.
	import { onDestroy } from 'svelte';
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import { m } from '$lib/paraglide/messages.js';
	import { mobile } from '$lib/mobile.svelte';
	import { readerUi } from '$lib/readerUi.svelte';
	import { selection } from '$lib/selection.svelte';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';

	let {
		tokens,
		label,
		phrase,
		textId,
		savedSenses,
		anchorId = ''
	}: {
		/** the video-language words this chunk stands for, punctuation excluded */
		tokens: Token[];
		/** the chunk's native-language text */
		label: string;
		/** the same words as they appear in the video */
		phrase: string;
		textId: string;
		savedSenses: Record<string, string>;
		anchorId?: string;
	} = $props();

	let active = $state(false);
	let shift = $state(0);
	let wrapperEl: HTMLSpanElement | undefined = $state();
	let cardEl: HTMLDivElement | undefined = $state();

	function show() {
		if (selection.dragging || selection.range) return;
		active = true;
	}
	function hide() {
		active = false;
	}
	function onFocusOut(event: FocusEvent) {
		if (!wrapperEl?.contains(event.relatedTarget as Node | null)) hide();
	}

	// On mobile the card lives in the inspector sheet, which takes one word.
	function onActivate(event: Event) {
		if (event.target !== wrapperEl || !mobile.active || tokens.length === 0) return;
		const token = tokens[0];
		readerUi.inspect({ textId, position: token.position, token, savedSenses });
	}

	$effect(() => {
		if (selection.dragging || selection.range) active = false;
	});

	// Keep the card clear of the study panel, as HoverToken does.
	$effect(() => {
		if (mobile.active || !active || !wrapperEl || !cardEl) {
			shift = 0;
			return;
		}
		const wrapperRect = wrapperEl.getBoundingClientRect();
		const cardRect = cardEl.getBoundingClientRect();
		const center = wrapperRect.left + wrapperRect.width / 2;
		const margin = 8;
		const panelEl = document.querySelector('[data-study-panel]');
		const rightLimit = (panelEl?.getBoundingClientRect().left ?? window.innerWidth) - margin;
		const cardLeft = center - cardRect.width / 2;
		const cardRight = center + cardRect.width / 2;
		shift = cardLeft < margin ? margin - cardLeft : cardRight > rightLimit ? rightLimit - cardRight : 0;
	});

	onDestroy(() => {
		if (tokens.some((t) => readerUi.inspectedToken?.token === t)) readerUi.clearInspect();
	});
</script>

<span
	bind:this={wrapperEl}
	id={anchorId || undefined}
	data-token-position={tokens[0]?.position}
	class="chunk"
	class:active
	tabindex="0"
	role="button"
	aria-label={`${label} — ${phrase}`}
	onmouseenter={show}
	onmouseleave={hide}
	onfocus={show}
	onfocusout={onFocusOut}
	onclick={onActivate}
	onkeydown={(e) => {
		if (e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			onActivate(e);
		}
	}}
>
	{label}{#if active && !mobile.active}
		<div
			bind:this={cardEl}
			class="card"
			role="tooltip"
			style={`--shift: ${shift}px`}
		>
			<Eyebrow size="sm">{m.inTheVideo()}</Eyebrow>
			<p class="phrase">{phrase}</p>
		</div>
	{/if}
</span>

<style>
	.chunk {
		position: relative;
		/* inline, not inline-block: a multi-word chunk must wrap across lines
		   with the surrounding text instead of jumping whole to the next line. */
		display: inline;
		border-radius: var(--radius-xs);
		cursor: default;
		/* No resting underline in the native transcript; hover/focus draws it. */
		text-decoration: underline;
		text-decoration-color: transparent;
		text-decoration-thickness: 2px;
		text-underline-offset: 3px;
		transition: text-decoration-color 120ms ease;
	}

	.chunk:hover,
	.chunk.active,
	.chunk:focus-visible {
		text-decoration-color: var(--main-color);
	}

	.chunk:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.card {
		position: absolute;
		left: calc(50% + var(--shift));
		top: calc(100% + 10px);
		transform: translateX(-50%);
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		width: 16rem;
		padding: 0.6rem 0.75rem;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		box-shadow: var(--elev-popover);
		z-index: 10;
		text-align: left;
		white-space: normal;
		text-decoration: none;
		color: var(--text-color);
	}

	.phrase {
		margin: 0;
		font-family: var(--font-display);
		font-size: var(--text-title-sm);
		line-height: 1.25;
	}
</style>
