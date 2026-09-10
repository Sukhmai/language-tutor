<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import StrengthChip from '$lib/StrengthChip.svelte';
	import MovementSummary from '$lib/practice/MovementSummary.svelte';
	import { statusColorVar } from '$lib/wordLabels';
	import type { GetPracticeTierFlowResponse } from '$lib/gen/vocab/v1/vocab_pb';

	// Where words moved between mastery tiers over the last 7 days. The bar
	// fills with the *destination* tier's colour -- a demotion reads as where
	// the word ended up, not where it fell from -- and error-colour for a slip.
	let {
		tierFlow,
		days = 7
	}: {
		tierFlow: GetPracticeTierFlowResponse | undefined;
		days?: number;
	} = $props();

	const TIER_RANK: Record<string, number> = { new: 0, learning: 1, familiar: 2, strong: 3, known: 4 };

	const rows = $derived.by(() => {
		const list = (tierFlow?.transitions ?? []).filter((t) => t.count > 0);
		const max = Math.max(1, ...list.map((t) => t.count));
		return list.map((t) => ({
			from: t.from,
			to: t.to,
			count: t.count,
			demotion: (TIER_RANK[t.to] ?? 0) < (TIER_RANK[t.from] ?? 0),
			fillPct: Math.round((t.count / max) * 100)
		}));
	});

	const upCount = $derived(tierFlow?.upCount ?? 0);
	const slippedCount = $derived(tierFlow?.slippedCount ?? 0);
</script>

{#if rows.length > 0}
	<section class="tier-flow">
		<div class="section-head">
			<p class="section-eyebrow">{m.practiceTierFlowTitle({ days })}</p>
			<span class="summary"><MovementSummary up={upCount} down={slippedCount} /></span>
		</div>
		<div class="rows">
			{#each rows as r (r.from + '>' + r.to)}
				<div class="row">
					<span class="transition">
						<StrengthChip status={r.from} />
						<span class="arrow" class:demotion={r.demotion}>{r.demotion ? '↓' : '↑'}</span>
						<StrengthChip status={r.to} />
					</span>
					<span class="bar">
						<span
							class="fill"
							style={`width:${r.fillPct}%;background:${r.demotion ? 'var(--error-color)' : `var(${statusColorVar(r.to)})`}`}
						></span>
					</span>
					<span class="count" class:demotion={r.demotion}>{r.count}</span>
				</div>
			{/each}
		</div>
	</section>
{/if}

<style>
	.tier-flow {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.section-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
	}

	.section-eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.summary {
		font-family: var(--font-mono);
		font-size: 0.5rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--dim);
	}

	.rows {
		display: flex;
		flex-direction: column;
	}

	.row {
		display: flex;
		align-items: center;
		gap: 0.875rem;
		padding: 0.5625rem 0;
		border-bottom: 1px solid var(--rule);
	}

	.transition {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		width: 11.5rem;
		flex: 0 0 auto;
	}

	.arrow {
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		color: var(--dim);
	}

	.arrow.demotion {
		color: var(--error-color);
	}

	.bar {
		flex: 1;
		display: flex;
		height: 6px;
		background: color-mix(in srgb, var(--sub-color) 12%, transparent);
	}

	.fill {
		height: 100%;
	}

	.count {
		width: 2rem;
		text-align: right;
		font-family: var(--font-display);
		font-size: 1rem;
		line-height: 1;
		color: var(--text-color);
	}

	.count.demotion {
		color: var(--error-color);
	}

	@media (max-width: 700px) {
		/* Two-line row: transition + count on line 1, full-width bar on line 2.
		   The StrengthChips are white-space:nowrap and overflow a fixed width. */
		.row {
			flex-wrap: wrap;
			gap: 0.5rem 0.875rem;
		}

		.transition {
			width: auto;
			flex: 1 1 auto;
		}

		.count {
			order: 2;
		}

		.bar {
			order: 3;
			flex-basis: 100%;
		}
	}
</style>
