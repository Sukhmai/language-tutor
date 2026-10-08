<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';

	let { up, down }: { up: number; down: number } = $props();
</script>

<span class="movement" aria-label={m.practiceMovementSummary({ up, down })}>
	<span class="up" aria-hidden="true">↑&thinsp;{up}</span>
	<span class="down" aria-hidden="true">↓&thinsp;{down}</span>
</span>

<style>
	.movement {
		display: inline-flex;
		align-items: baseline;
		gap: 0.625em;
		font-variant-numeric: tabular-nums;
	}

	.up {
		color: var(--success-color);
	}

	.down {
		color: var(--label-tense);
	}
</style>
