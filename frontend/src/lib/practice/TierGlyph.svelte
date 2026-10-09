<script lang="ts">
	import { statusLabel } from '$lib/wordLabels';

	// 5 signal bars for a word's mastery tier -- reuses the tier ordering
	// already implicit in review.MasteryTiers / wordLabels.ts's STATUS_LABELS
	// rather than redefining it here.
	const TIER_RANK: Record<string, number> = {
		new: 0,
		learning: 1,
		familiar: 2,
		strong: 3,
		known: 4
	};

	let {
		tier,
		gainedToday = false,
		missed = false
	}: {
		tier: string;
		// The bar just crossed today renders in --success-color instead of --main-color.
		gainedToday?: boolean;
		// A missed recap row: the top filled bar renders in --error-color.
		missed?: boolean;
	} = $props();

	const HEIGHTS = [4, 6, 8, 10, 12];
	const rank = $derived(TIER_RANK[tier] ?? 0);
	// Tier rank 0 (new) has no filled bars at all; rank 1 (learning) fills
	// bar index 0, etc.
	const filledCount = $derived(rank);

	function barColor(index: number): string {
		if (index >= filledCount) return 'var(--pending)';
		if (missed && index === filledCount - 1) return 'var(--error-color)';
		if (gainedToday && index === filledCount - 1) return 'var(--success-color)';
		return 'var(--main-color)';
	}
</script>

<span
	class="tier-glyph"
	style="--pending: color-mix(in srgb, var(--sub-color) 30%, var(--bg-color))"
	role="img"
	aria-label={statusLabel(tier)}
>
	{#each HEIGHTS as h, i (i)}
		<i style={`height:${h}px; background:${barColor(i)}`}></i>
	{/each}
</span>

<style>
	.tier-glyph {
		display: inline-flex;
		align-items: flex-end;
		gap: 1.5px;
		height: 12px;
	}

	.tier-glyph i {
		width: 3px;
		border-radius: var(--radius-xs);
	}
</style>
