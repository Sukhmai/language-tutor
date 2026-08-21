<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
</script>

<!-- The centre column with no word selected. The rail and the panel are the
     layout's; this route only owns what sits between them. -->
<main>
	<p class="empty">{m.vocabPickAWord()}</p>
</main>

<style>
	main {
		flex: 1 1 auto;
		min-width: 0;
		max-width: 30rem;
		margin: 0 auto;
		padding: 3rem 1.5rem;
	}

	.empty {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 1.0625rem;
		color: var(--sub-color);
	}
</style>
