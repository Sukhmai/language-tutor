<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import { passageColorVar } from '$lib/passageColor';
	import { BeginNextSet } from '$lib/practice/beginNextSet.svelte';
	import type { GetPracticePassagesResponse } from '$lib/gen/vocab/v1/vocab_pb';

	let {
		passages,
		nextAnchorTextId = ''
	}: {
		passages: GetPracticePassagesResponse | undefined;
		// The next set's anchor passage -- its row gets the hatched ghost
		// preview and the ▶ button.
		nextAnchorTextId?: string;
	} = $props();

	const rows = $derived(passages?.passages ?? []);
	const beginNextSet = new BeginNextSet();

	// 5-word ghost preview, capped by however many words are actually left.
	const GHOST_WORDS = 5;

	function barWidths(row: (typeof rows)[number], isNext: boolean) {
		const total = row.totalLexemes;
		if (total <= 0) return { base: '0%', gain: '0%', ghost: '0%' };
		const before = Math.min(row.knownShareBefore, 1);
		const now = Math.min(row.knownShareNow, 1);
		const remaining = total - row.knownLexemesNow;
		const ghostFraction = isNext && remaining > 0 ? Math.min(GHOST_WORDS, remaining) / total : 0;
		return {
			base: `${before * 100}%`,
			gain: `${Math.max(now - before, 0) * 100}%`,
			ghost: `${Math.min(ghostFraction, 1 - now) * 100}%`
		};
	}
</script>

{#if rows.length > 0}
	<section class="passages">
		<div class="rows">
			{#each rows as p (p.textId)}
				{@const isNext = !!nextAnchorTextId && p.textId === nextAnchorTextId}
				{@const retired = p.totalLexemes > 0 && p.knownLexemesNow >= p.totalLexemes}
				{@const widths = barWidths(p, isNext)}
				<div class="row" class:retired class:next={isNext} style={`--pc: var(${passageColorVar(p.textId)})`}>
					<i class="square"></i>
					<a class="title" href={`/?id=${p.textId}`}>{p.title || m.practicePassageUntitled()}</a>
					<div class="bar">
						<div class="base" style={`width:${widths.base}`}></div>
						<div class="gain" style={`width:${widths.gain}`}></div>
						{#if isNext}
							<div class="ghost" style={`width:${widths.ghost}`}></div>
						{/if}
					</div>
					<span class="count">
						{#if retired}✓{:else}{p.knownLexemesNow}/{p.totalLexemes}{/if}
					</span>
					<span class="play-slot">
						{#if isNext}
							<button
								type="button"
								class="play"
								aria-label={m.practiceBeginSetPlain()}
								aria-busy={beginNextSet.inFlight}
								onclick={beginNextSet.begin}
							>
								▶
							</button>
						{/if}
					</span>
				</div>
			{/each}
		</div>
	</section>
{/if}

<style>
	.passages {
		display: flex;
		flex-direction: column;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.rows {
		display: flex;
		flex-direction: column;
	}

	.row {
		display: grid;
		grid-template-columns: 12px minmax(0, 1fr) 240px 64px 36px;
		align-items: center;
		gap: 0.875rem;
		margin: 0 -0.5rem;
		padding: 0.75rem 0.5rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 25%, transparent);
	}

	.row:not(.next) {
		background: none;
	}

	.row.next {
		background: color-mix(in srgb, var(--pc) 9%, transparent);
	}

	.square {
		width: 10px;
		height: 10px;
		border-radius: var(--radius-xs);
		background: var(--pc);
	}

	.title {
		overflow: hidden;
		font-family: var(--font-display);
		font-size: var(--text-title-sm);
		color: var(--text-color);
		text-decoration: none;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.row.retired .title {
		color: var(--success-color);
	}

	.bar {
		position: relative;
		display: flex;
		height: 7px;
		overflow: hidden;
		border-radius: var(--radius-xs);
		background: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
	}

	.bar > div {
		height: 100%;
		transition: width 0.5s ease;
	}

	.base {
		background: color-mix(in srgb, var(--main-color) 35%, transparent);
	}

	.gain {
		background: var(--main-color);
	}

	.ghost {
		background: repeating-linear-gradient(
			135deg,
			var(--main-color) 0 2px,
			transparent 2px 5px
		);
	}

	.count {
		text-align: right;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		font-weight: 600;
		color: var(--text-color);
	}

	.row.retired .count {
		color: var(--success-color);
	}

	.play-slot {
		display: flex;
		justify-content: flex-end;
	}

	.play {
		display: grid;
		width: 32px;
		height: 32px;
		place-items: center;
		padding: 0 0 0 2px;
		border: 1px solid var(--main-color);
		border-radius: 50%;
		background: var(--main-color);
		color: var(--bg-color);
		font-size: var(--text-label-md);
		cursor: pointer;
	}

	.play:hover {
		background: color-mix(in srgb, var(--main-color) 92%, var(--text-color));
	}

	.play[aria-busy='true'] {
		opacity: 0.7;
		pointer-events: none;
	}

	@media (max-width: 700px) {
		.row {
			grid-template-columns: 12px minmax(0, 1fr) 44px;
			grid-template-areas: 'square title play' 'bar bar bar' 'count count count';
			row-gap: 0.375rem;
		}

		.square {
			grid-area: square;
		}
		.title {
			grid-area: title;
		}
		.play-slot {
			grid-area: play;
		}
		.bar {
			grid-area: bar;
		}
		.count {
			grid-area: count;
			text-align: left;
		}
	}
</style>
