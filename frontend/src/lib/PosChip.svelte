<script lang="ts">
	import { posLabel } from '$lib/wordLabels';

	let { pos }: { pos: string } = $props();
</script>

<span class="pos">{posLabel(pos)}</span>

<style>
	.pos {
		padding: 0.18rem 0.38rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 45%, transparent);
		border-radius: 999px;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		white-space: nowrap;
	}
</style>
