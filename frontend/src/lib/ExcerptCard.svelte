<script lang="ts">
	import { flip } from 'svelte/animate';
	import { fade } from 'svelte/transition';
	import { m } from '$lib/paraglide/messages.js';
	import SessionArc from '$lib/SessionArc.svelte';
	import ExcerptStart from '$lib/ExcerptStart.svelte';
	import { excerptPanel, scrollToExcerpt } from '$lib/excerptState.svelte';
	import { selection } from '$lib/selection.svelte';
	import { formatClockRange } from '$lib/formatClock';
	import { VIDEO_SET_SHAPE } from '$lib/practice/videoSets';
	import { doneCount, EXCERPT_MINUTES, type ExcerptEntry, type ExcerptRange } from '$lib/practice/excerpts';

	// The thread page's excerpts, at the top of the study panel (desktop) or
	// the reader sheet (mobile). The sheet splits it: "compact" (count and the
	// start button) in its peek, "rows" (the list) in its body. shortcut binds
	// ↵ to start the selected excerpt; only the visible instance may take it.
	let {
		mode = 'full',
		shortcut = false
	}: { mode?: 'full' | 'compact' | 'rows'; shortcut?: boolean } = $props();
	const showRows = $derived(mode !== 'compact');
	const showStart = $derived(mode !== 'rows');

	const entries = $derived(excerptPanel.entries);
	const selected = $derived(excerptPanel.selectedEntry);
	const done = $derived(doneCount(entries));
	let starter: ExcerptStart | undefined = $state();

	// Collapsed, the list is a window of VISIBLE_ROWS centered on the selected
	// row (clamped at the ends), so you can step both up and down from it.
	const VISIBLE_ROWS = 3;
	// Rows glide to their new slot when the window recenters; none of it
	// plays under reduced motion.
	const motion = $derived(
		typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 1
	);
	let expanded = $state(false);
	const collapsible = $derived(entries.length > VISIBLE_ROWS);
	const shown = $derived.by(() => {
		if (expanded || !collapsible) return entries;
		const at = Math.max(entries.indexOf(selected!), 0);
		const start = Math.min(Math.max(at - 1, 0), entries.length - VISIBLE_ROWS);
		return entries.slice(start, start + VISIBLE_ROWS);
	});

	function rangeLabel(e: ExcerptRange): string {
		return e.hasAudio ? formatClockRange(e.startMillis, e.endMillis) : m.excerptTextOnly();
	}

	function select(entry: ExcerptEntry) {
		excerptPanel.selected = entry.tokenStart;
		scrollToExcerpt(entry.tokenStart);
	}

	function onKeydown(event: KeyboardEvent) {
		if (!shortcut || event.key !== 'Enter' || event.defaultPrevented) return;
		if (event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return;
		if (selection.range || selection.askOpen || selection.focusOpen) return;
		const target = event.target as HTMLElement | null;
		if (target?.closest('input, textarea, select, button, a, [contenteditable="true"], [data-token-position]')) return;
		event.preventDefault();
		starter?.start();
	}
</script>

<svelte:window onkeydown={onKeydown} />

{#if excerptPanel.visible && selected}
	<section class="excerpt-card {mode}" aria-label={m.excerptPanelTitle()}>
		{#if showStart}
			<div class="card-head">
				<p>{m.excerptPanelTitle()}</p>
				<span>{done}/{entries.length}</span>
			</div>
		{/if}

		{#if showRows}
			<div class="rows">
				{#each shown as entry (entry.tokenStart)}
					{@const isSelected = entry === selected}
					<button
						type="button"
						class="row"
						class:selected={isSelected}
						animate:flip={{ duration: 420 * motion }}
						in:fade={{ duration: 320 * motion }}
						aria-pressed={isSelected}
						onclick={() => select(entry)}
						onmouseenter={() => (excerptPanel.hovered = entry.tokenStart)}
						onmouseleave={() => (excerptPanel.hovered = null)}
						onfocus={() => (excerptPanel.hovered = entry.tokenStart)}
						onblur={() => (excerptPanel.hovered = null)}
					>
						<span class="row-top">
							<span class="row-time">{rangeLabel(entry)}</span>
							{#if entry.done}
								<span class="status done">{entry.done.correct}/{entry.done.graded}</span>
							{:else if entry.state === 'next'}
								<span class="status next">{m.excerptNextStatus()}</span>
							{:else}
								<span class="status">{m.excerptMinutes({ n: EXCERPT_MINUTES })}</span>
							{/if}
						</span>
						<span class="row-text">{entry.text}</span>
						<SessionArc
							items={entry.done ? entry.done.items : VIDEO_SET_SHAPE}
							size="rail"
							variant={entry.done ? 'historical' : 'preview'}
						/>
					</button>
				{/each}
			</div>
		{/if}

		{#if selected.done && showRows}
			<a class="recap-link" href={`/practice/video/${selected.done.setId}/recap`}>{m.excerptRecap()} →</a>
		{/if}
		{#if showStart}
			<ExcerptStart
				bind:this={starter}
				threadId={excerptPanel.threadId}
				textId={excerptPanel.textId}
				excerpt={selected}
				activeSetId={selected.activeSetId}
				variant="wide"
				label={selected.activeSetId ? m.excerptResume() : m.excerptStart({ n: selected.number })}
			/>
		{/if}
	</section>
{/if}

<style>
	.excerpt-card {
		display: flex;
		flex-direction: column;
		gap: 10px;
		padding: 13px;
		border: 1px solid var(--main-color);
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--main-color) 5%, transparent);
	}

	.excerpt-card.compact {
		gap: 8px;
		padding: 10px 11px;
	}

	/* The sheet body: just the list, under the peek's card. */
	.excerpt-card.rows {
		padding: 0;
		border: 0;
		background: none;
	}

	.card-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 8px;
	}

	.card-head p {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--main-color);
	}

	.card-head span {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.rows {
		display: flex;
		flex-direction: column;
		gap: 4px;
	}

	/* Expanded, the list scrolls inside the card so its border and the start
	   button stay whole. The sheet's body scrolls itself. */
	.excerpt-card.full .rows {
		min-height: 0;
		max-height: 42vh;
		overflow-y: auto;
	}

	.toggle {
		align-self: flex-start;
		padding: 2px 9px;
		border: 0;
		background: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
		cursor: pointer;
	}

	.toggle:hover,
	.toggle:focus-visible {
		color: var(--main-color);
	}

	.row {
		display: flex;
		flex-direction: column;
		gap: 5px;
		width: 100%;
		padding: 8px 9px;
		border: 1px solid transparent;
		border-radius: var(--radius-sm);
		background: none;
		color: inherit;
		font: inherit;
		text-align: left;
		cursor: pointer;
	}

	.row:hover {
		background: color-mix(in srgb, var(--bg-color) 55%, transparent);
	}

	.row.selected {
		border-color: var(--main-color);
		background: var(--bg-color);
	}

	.row:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.row-top {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
	}

	.row-time {
		color: var(--main-color);
	}

	.status {
		font-weight: 600;
		color: var(--sub-color);
	}

	.status.done {
		color: var(--success-color);
	}

	.status.next {
		color: var(--main-color);
	}

	.row-text {
		display: -webkit-box;
		overflow: hidden;
		font-size: var(--text-body-sm);
		font-style: italic;
		line-height: 1.4;
		color: color-mix(in srgb, var(--sub-color) 30%, var(--text-color));
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
	}

	.recap-link {
		align-self: flex-end;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--success-color);
		text-underline-offset: 3px;
	}

</style>
