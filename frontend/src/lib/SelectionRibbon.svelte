<script lang="ts">
	import type { SentenceTranslation, Token } from '$lib/gen/text/v1/text_pb';
	import { m } from '$lib/paraglide/messages.js';
	import {
		actionHasCard,
		PHRASE_ACTIONS,
		selection,
		type SelectionAction
	} from '$lib/selection.svelte';
	import SelectionActionIcon from '$lib/SelectionActionIcon.svelte';
	import SelectionCard from '$lib/SelectionCard.svelte';

	let {
		textId,
		tokens,
		sentenceTranslations,
		savedSenses
	}: {
		textId: string;
		tokens: Token[];
		sentenceTranslations: SentenceTranslation[];
		savedSenses: Record<string, string>;
	} = $props();

	const cardOpen = $derived(actionHasCard(selection.action));

	let wrapperEl: HTMLDivElement | undefined = $state();
	let clampX = $state(selection.rect?.centreX ?? 0);

	// Centre the wrapper on the selection, then clamp so its widest form (the
	// expanded card) never slides under the study panel, which paints over it.
	// Mirrors HoverToken's right-edge $effect.
	$effect(() => {
		const rect = selection.rect;
		selection.action; // re-measure when the card opens/closes
		if (!rect || !wrapperEl) return;
		const measured = wrapperEl.getBoundingClientRect().width;
		const width = measured || (cardOpen ? 426 : 345);
		const main = wrapperEl.closest('main')?.getBoundingClientRect();
		const panelLeft =
			document.querySelector('[data-study-panel]')?.getBoundingClientRect().left ??
			(main ? main.right : window.innerWidth);
		const rightEdge = main ? Math.min(rect.columnWidth, panelLeft - main.left) : rect.columnWidth;
		const half = width / 2;
		clampX = Math.min(Math.max(rect.centreX, half + 8), Math.max(rightEdge - half - 8, half + 8));
	});
</script>

{#snippet icon(name: SelectionAction)}
	<SelectionActionIcon {name} />
{/snippet}

<div
	bind:this={wrapperEl}
	class="ribbon-wrap"
	data-selection-ui
	style="left: {clampX}px; top: {(selection.rect?.lastLineBottom ?? 0) + 8}px"
	onmousedown={(e) => e.stopPropagation()}
	role="presentation"
>
	<div class="ribbon" role="toolbar" aria-label={m.selectionRibbonLabel()}>
		{#each PHRASE_ACTIONS as b (b.id)}
			<button
				type="button"
				class="act"
				class:active={selection.action === b.id}
				aria-pressed={selection.action === b.id}
				onclick={() => selection.pick(b.id)}
			>
				{@render icon(b.id)}
				<span class="label">{b.label()}</span>
			</button>
		{/each}
		<span class="divider" aria-hidden="true"></span>
		<button type="button" class="dismiss" aria-label={m.selectionDismiss()} onclick={() => selection.clear()}>
			×
		</button>
	</div>

	{#if cardOpen}
		<SelectionCard {textId} {tokens} {sentenceTranslations} {savedSenses} />
	{/if}
</div>

<style>
	.ribbon-wrap {
		position: absolute;
		transform: translateX(-50%);
		z-index: 30;
		animation: sel-ribbon-in 120ms ease;
	}

	.ribbon {
		display: flex;
		align-items: center;
		gap: 2px;
		padding: 4px;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		box-shadow: var(--elev-popover);
	}

	.act {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 3px;
		padding: 6px 9px;
		border: none;
		border-radius: var(--radius-sm);
		background: transparent;
		color: var(--text-color);
		cursor: pointer;
		transition: background 100ms ease;
	}

	.act:hover {
		background: color-mix(in srgb, var(--main-color) 12%, transparent);
	}

	.act.active {
		background: var(--main-color);
		color: var(--bg-color);
	}

	.act:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.label {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.divider {
		width: 1px;
		height: 22px;
		margin: 0 3px;
		background: color-mix(in srgb, var(--sub-color) 50%, transparent);
	}

	.dismiss {
		display: flex;
		align-items: center;
		justify-content: center;
		width: 24px;
		height: 28px;
		border: none;
		background: none;
		color: var(--sub-color);
		font-family: var(--font-body);
		font-size: var(--text-title-sm);
		line-height: 1;
		cursor: pointer;
	}

	.dismiss:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	@keyframes sel-ribbon-in {
		from {
			opacity: 0;
			transform: translateX(-50%) translateY(4px);
		}
		to {
			opacity: 1;
			transform: translateX(-50%);
		}
	}
</style>
