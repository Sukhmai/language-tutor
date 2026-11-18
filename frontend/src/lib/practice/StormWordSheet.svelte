<script lang="ts">
	import BottomSheet from '$lib/BottomSheet.svelte';
	import PosChip from '$lib/PosChip.svelte';
	import { sheetPresence } from '$lib/sheetPresence.svelte';
	import WordPanel from '$lib/WordPanel.svelte';
	import type { GetWordDetailResponse } from '$lib/gen/vocab/v1/vocab_pb';
	import { focusTrap } from '$lib/focusTrap';
	import { mobile } from '$lib/mobile.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import type { SheetDetent } from '$lib/readerUi.svelte';
	import type { StormResult } from '$lib/practice/storm';
	import { onMount } from 'svelte';

	// The Word Storm recap's word sheet: the word as this run met it (left)
	// beside its mastery history (right, WordPanel). Desktop is a centred modal
	// dialog (a bottom sheet implies dragging, which a mouse doesn't do); below 700px it is the same BottomSheet the vocab pages use, with
	// the mastery panel stacked under the word.

	let {
		ledger,
		index,
		language,
		pos,
		details,
		onindex,
		onclose,
		onneed
	}: {
		ledger: StormResult[];
		index: number;
		language: string;
		// Part of speech by lemma, from the run's word list.
		pos: Record<string, string>;
		// Word detail by user-word id: absent = not requested yet.
		details: Record<string, GetWordDetailResponse | 'loading' | 'error'>;
		onindex: (next: number) => void;
		onclose: () => void;
		// Ask the page to have these user-word ids' detail loaded.
		onneed: (ids: string[]) => void;
	} = $props();

	const row = $derived(ledger[index]);
	const entry = $derived(row?.userWordId ? details[row.userWordId] : undefined);
	const detail = $derived(entry && entry !== 'loading' && entry !== 'error' ? entry : undefined);
	const stormIndex = $derived(detail ? detail.history.findIndex((e) => e.source === 'storm') : -1);

	const missedRows = $derived(ledger.filter((r) => !r.ok));
	const correctRows = $derived(ledger.filter((r) => r.ok));
	const position = $derived.by(() => {
		if (!row) return '';
		if (!row.ok) {
			const i = missedRows.indexOf(row) + 1;
			return `${m.practiceMissedPill()} · ${m.stormSheetPosition({ i, total: missedRows.length })}`;
		}
		return m.stormSheetPosition({ i: correctRows.indexOf(row) + 1, total: correctRows.length });
	});

	// Current word plus both neighbours, so stepping rarely waits.
	$effect(() => {
		const ids = [index, index + 1, index - 1]
			.map((i) => ledger[(i + ledger.length) % ledger.length]?.userWordId)
			.filter((id): id is string => !!id);
		onneed(ids);
	});

	function step(dir: 1 | -1) {
		if (ledger.length === 0) return;
		onindex((index + dir + ledger.length) % ledger.length);
	}

	function onWindowKey(event: KeyboardEvent) {
		if (event.metaKey || event.ctrlKey || event.altKey) return;
		if (event.key === 'ArrowLeft') {
			event.preventDefault();
			step(-1);
		} else if (event.key === 'ArrowRight') {
			event.preventDefault();
			step(1);
		}
	}

	// Mobile detent. Dragging down to the peek strip (or tapping the scrim)
	// dismisses rather than docking: this sheet is a modal, not a persistent one.
	let detent = $state<SheetDetent>('half');
	function onDetent(next: SheetDetent) {
		if (next === 'peek' || next === 'retracted') onclose();
		else detent = next;
	}

	let scroller: HTMLElement | undefined = $state();
	$effect(() => {
		void index;
		scroller?.scrollTo({ top: 0 });
	});

	// Tell floating UI (the account nudge) a modal is up on desktop.
	$effect(() => {
		if (mobile.active) return;
		return sheetPresence.acquire();
	});

	onMount(() => {
		const previous = document.body.style.overflow;
		document.body.style.overflow = 'hidden';
		return () => {
			document.body.style.overflow = previous;
		};
	});
</script>

<svelte:window onkeydown={onWindowKey} />

{#snippet topBar()}
	<div class="top">
		<button type="button" class="nav" aria-label={m.stormSheetPrevious()} onclick={() => step(-1)}>←</button>
		<span class="position" class:missed={!row.ok} class:right={row.ok}>{position}</span>
		<button type="button" class="nav" aria-label={m.stormSheetNext()} onclick={() => step(1)}>→</button>
		<span class="spacer"></span>
		<button type="button" class="close" aria-label={m.closeButton()} onclick={onclose}>
			<svg viewBox="0 0 24 24" width="11" height="11" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><path d="M5 5l14 14M19 5L5 19" /></svg>
			{#if !mobile.active}<kbd>esc</kbd>{/if}
		</button>
	</div>
{/snippet}

{#snippet wordColumn()}
	<div class="word" lang={language}>
		<div class="identity">
			<h2>{row.lemma}</h2>
			{#if pos[row.lemma]}<PosChip pos={pos[row.lemma]} />{/if}
			<span class="rank">#{row.rank}</span>
		</div>
		<div class="answer">
			{#if row.ok}
				<span class="ok">✓ {row.attempt}</span>
			{:else if row.attempt}
				<span class="attempt">{row.attempt}</span>
			{:else}
				<span class="skipped">—</span>
			{/if}
			<span class="ms">{(row.ms / 1000).toFixed(1)}s</span>
		</div>
		<div class="meanings">
			<span class="eyebrow">{m.vocabMeaningsLabel({ count: row.senses.length })}</span>
			<ol>
				{#each row.senses as sense, i (i)}
					<li class:first={i === 0} class:right={i === 0 && row.ok} class:missed={i === 0 && !row.ok}>
						<span class="n">{i + 1}</span>
						<span>{sense}</span>
					</li>
				{/each}
			</ol>
		</div>
	</div>
{/snippet}

{#snippet masteryColumn()}
	{#if row.userWordId}
		<div class="mastery" aria-busy={entry === 'loading' || entry === undefined}>
			{#if detail}
				<WordPanel
					embedded
					word={detail.word}
					history={detail.history}
					reviewCount={detail.reviewCount}
					correctCount={detail.correctCount}
					contextCount={detail.contextCount}
					tiers={detail.tiers}
					highlightIndex={stormIndex}
					lastPointTone={row.ok ? 'ok' : 'miss'}
				/>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet content()}
	<div
		class="trap"
		role="dialog"
		aria-modal="true"
		aria-label={row.lemma}
		tabindex="-1"
		use:focusTrap={{ onEscape: onclose }}
	>
		{@render topBar()}
		<div class="body" class:stacked={mobile.active} class:solo={!row.userWordId} bind:this={scroller}>
			{@render wordColumn()}
			{@render masteryColumn()}
		</div>
	</div>
{/snippet}

{#if row}
	{#if mobile.active}
		<BottomSheet {detent} {onDetent} label={row.lemma}>
			{#snippet peek()}
				<p class="word-peek">{row.lemma}</p>
			{/snippet}
			{@render content()}
		</BottomSheet>
	{:else}
		<div class="scrim" role="presentation" onclick={onclose}></div>
		<div class="dialog">
			{@render content()}
		</div>
	{/if}
{/if}

<style>
	.word-peek {
		margin: 0;
		padding: 4px 16px 12px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.scrim {
		position: fixed;
		inset: 0;
		z-index: 21;
		background: color-mix(in srgb, var(--bg-color) 55%, transparent);
		animation: fade 160ms ease-out;
	}

	.dialog {
		position: fixed;
		inset: 0;
		z-index: 22;
		display: flex;
		flex-direction: column;
		width: min(808px, calc(100vw - 48px));
		height: fit-content;
		max-height: 76vh;
		margin: auto;
		overflow: hidden;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sheet);
		box-shadow: var(--elev-sheet);
		animation: pop 160ms ease-out;
	}

	@keyframes fade {
		from {
			opacity: 0;
		}
	}

	@keyframes pop {
		from {
			opacity: 0;
			transform: scale(0.98);
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.scrim,
		.dialog {
			animation: none;
		}
	}

	.trap {
		display: flex;
		flex: 1 1 auto;
		min-height: 0;
		flex-direction: column;
		outline: none;
	}

	.top {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 10px 28px 14px;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.nav,
	.close {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 8px;
		height: 30px;
		border: 1px solid color-mix(in srgb, var(--sub-color) 40%, transparent);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		color: var(--text-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		cursor: pointer;
	}

	.nav {
		width: 30px;
	}

	.close {
		padding: 0 10px;
	}

	.nav:focus-visible,
	.close:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	kbd {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.position {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.position.missed {
		color: var(--error-color);
	}

	.position.right {
		color: var(--success-color);
	}

	.spacer {
		flex: 1;
	}

	.body {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 340px;
		flex: 1 1 auto;
		min-height: 0;
		overflow-y: auto;
	}

	.body.solo {
		grid-template-columns: minmax(0, 1fr);
	}

	.body.stacked {
		grid-template-columns: minmax(0, 1fr);
	}

	.word {
		display: flex;
		flex-direction: column;
		gap: 14px;
		padding: 22px 28px 28px;
	}

	.identity {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 12px;
	}

	h2 {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-weight: 400;
		font-size: var(--text-title-lg);
		line-height: 1.1;
	}

	.rank {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.answer {
		display: flex;
		align-items: baseline;
		gap: 10px;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
	}

	.ok {
		color: var(--success-color);
	}

	.skipped {
		color: var(--error-color);
	}

	.attempt {
		color: var(--error-color);
		text-decoration: line-through;
		text-decoration-color: color-mix(in srgb, var(--error-color) 60%, transparent);
	}

	.ms {
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.meanings {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}

	.eyebrow {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	ol {
		display: flex;
		margin: 0;
		padding: 0;
		flex-direction: column;
		list-style: none;
	}

	li {
		display: flex;
		gap: 10px;
		padding: 5px 0 5px 12px;
		border-left: 2px solid transparent;
		font-family: var(--font-body);
		font-size: var(--text-body);
		line-height: 1.45;
	}

	li.right {
		border-left-color: var(--success-color);
	}

	li.missed {
		border-left-color: var(--error-color);
	}

	.n {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.mastery {
		display: flex;
		flex-direction: column;
		padding: 22px 24px 28px;
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.stacked .mastery {
		border-left: 0;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	@media (max-width: 700px) {
		.top {
			padding-left: 16px;
			padding-right: 16px;
		}

		.word {
			padding-left: 16px;
			padding-right: 16px;
		}

		.mastery {
			padding-left: 16px;
			padding-right: 16px;
		}
	}
</style>
