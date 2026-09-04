<script lang="ts">
	let {
		label,
		href,
		onclick
	}: { label: string; href?: string; onclick?: () => void } = $props();
</script>

{#if href}
	<a class="exit" {href}>{label}</a>
{:else}
	<button type="button" class="exit" {onclick}>{label}</button>
{/if}

<style>
	.exit {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--sub-color);
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		padding: 4px 9px;
		background: none;
		text-decoration: none;
		cursor: pointer;
	}

	.exit:hover {
		color: var(--error-color);
		border-color: var(--error-color);
	}

	.exit:focus-visible {
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
	}
</style>
