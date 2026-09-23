<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';

	let {
		weeksKept,
		recentWeeks
	}: {
		weeksKept: number;
		// Last 12 weeks, oldest first; true = kept.
		recentWeeks: boolean[];
	} = $props();
</script>

<div class="week-run">
	<span class="count">{weeksKept}</span>
	<div class="strip">
		<span class="label">{m.practiceWeeksLabel()}</span>
		<div class="tiles">
			{#each recentWeeks as kept, i (i)}
				<i class:kept></i>
			{/each}
		</div>
	</div>
</div>

<style>
	.week-run {
		display: flex;
		align-items: center;
		gap: 0.875rem;
	}

	.count {
		font-family: var(--font-display);
		font-size: 3.25rem;
		line-height: 0.9;
		letter-spacing: -0.03em;
	}

	.strip {
		display: flex;
		flex-direction: column;
		gap: 0.3125rem;
	}

	.label {
		font-family: var(--font-mono);
		font-size: 0.6563rem;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--main-color);
	}

	.tiles {
		display: flex;
		gap: 3px;
	}

	.tiles i {
		width: 10px;
		height: 14px;
		border-radius: 1px;
		border: 1px solid var(--main-color);
		background: none;
	}

	.tiles i.kept {
		background: var(--main-color);
	}
</style>
