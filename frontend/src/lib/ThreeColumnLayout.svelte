<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		left,
		right,
		children
	}: {
		left: Snippet;
		right: Snippet;
		children: Snippet;
	} = $props();
</script>

<!-- The columns bring their own widths, sticky behavior, and responsive
     treatment. This component owns only their shared reading/workspace
     structure, so routes can swap their contents without duplicating it. -->
<div class="three-column-layout">
	{@render left()}
	{@render children()}
	{@render right()}
</div>

<style>
	.three-column-layout {
		/* The navigation rail is part of the shared shell, so switching
		   workspace modes never moves the centre column horizontally. */
		--left-rail-width: 16.75rem;
		display: flex;
		align-items: flex-start;
		width: 100%;
		margin: 0 auto;
	}

	@media (max-width: 700px) {
		.three-column-layout {
			flex-direction: column;
		}
	}
</style>
