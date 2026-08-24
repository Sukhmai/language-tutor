<script lang="ts">
	import { statusColorVar, statusLabel } from '$lib/wordLabels';

	let { status, label }: { status: string; label?: string } = $props();
	const chipLabel = $derived(label ?? statusLabel(status));
</script>

<span class="strength" style={`--chip-color: var(${statusColorVar(status)})`}>{chipLabel}</span>

<style>
	.strength {
		padding: 0.18rem 0.38rem;
		border: 1px solid var(--chip-color);
		border-radius: 999px;
		color: var(--chip-color);
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		white-space: nowrap;
	}
</style>
