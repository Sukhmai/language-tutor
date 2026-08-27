<script lang="ts">
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, type SelectionAction } from '$lib/selection.svelte';
	import SelectionCard from '$lib/SelectionCard.svelte';

	let {
		textId,
		content,
		tokens,
		savedSenses
	}: {
		textId: string;
		content: string;
		tokens: Token[];
		savedSenses: Record<string, string>;
	} = $props();

	const buttons: { id: SelectionAction; label: () => string }[] = [
		{ id: 'listen', label: m.selectionActionListen },
		{ id: 'shadow', label: m.selectionActionShadow },
		{ id: 'translate', label: m.selectionActionTranslate },
		{ id: 'grammar', label: m.selectionActionGrammar },
		{ id: 'ask', label: m.selectionActionAsk }
	];

	const cardOpen = $derived(
		selection.action === 'listen' || selection.action === 'translate' || selection.action === 'grammar'
	);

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
	<svg class="ico" viewBox="0 0 16 16" aria-hidden="true">
		{#if name === 'listen'}
			<path d="M2.5 6H5L8.5 3V13L5 10H2.5Z" />
			<path d="M11 5.4C12.6 7.4 12.6 8.6 11 10.6" />
			<path d="M12.7 3.8C15.1 6.4 15.1 9.6 12.7 12.2" />
		{:else if name === 'shadow'}
			<path d="M8 2.5A1.9 1.9 0 0 1 9.9 4.4V7.4A1.9 1.9 0 0 1 6.1 7.4V4.4A1.9 1.9 0 0 1 8 2.5Z" />
			<path d="M4.6 7.4A3.4 3.4 0 0 0 11.4 7.4" />
			<path d="M8 10.8V13.4" />
			<path d="M6 13.5H10" />
		{:else if name === 'translate'}
			<path d="M2.5 5.5H10.5" />
			<path d="M8 3L10.5 5.5L8 8" />
			<path d="M13.5 10.5H5.5" />
			<path d="M8 8L5.5 10.5L8 13" />
		{:else if name === 'grammar'}
			<path d="M4 3.7H12" />
			<path d="M4 6.6H12" />
			<path d="M4 9.4H9" />
			<path d="M4 12.3H10.5" />
		{:else if name === 'ask'}
			<path d="M3 3.5H13V10.5H7L4.5 13V10.5H3Z" />
			<path d="M6.6 6A1.5 1.5 0 0 1 9.4 6.6C9.4 7.6 8 7.7 8 8.6" />
			<path d="M8 10.2H8.01" />
		{/if}
	</svg>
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
		{#each buttons as b (b.id)}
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
		<SelectionCard {textId} {content} {tokens} {savedSenses} />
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
		border-radius: 5px;
		box-shadow: 0 10px 28px color-mix(in srgb, var(--text-color) 22%, transparent);
	}

	.act {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 3px;
		padding: 6px 9px;
		border: none;
		border-radius: 4px;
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
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
	}

	.ico {
		width: 15px;
		height: 15px;
		fill: none;
		stroke: currentColor;
		stroke-width: 1.3;
		stroke-linecap: round;
		stroke-linejoin: round;
	}

	.label {
		font-family: var(--font-mono);
		font-size: 9.5px;
		letter-spacing: 0.08em;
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
		font-size: 17px;
		line-height: 1;
		cursor: pointer;
	}

	.dismiss:focus-visible {
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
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
