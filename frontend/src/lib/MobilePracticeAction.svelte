<script lang="ts">
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { rememberReturnTo } from '$lib/returnTo';
	import Button from '$lib/ui/Button.svelte';

	let { dueCount = 0, paused = false }: { dueCount?: number; paused?: boolean } = $props();

	function rememberPractice() {
		rememberReturnTo(page.url.pathname + page.url.search);
	}
</script>

{#if paused}
	<span class="paused">{m.readerPausedLabel()}</span>
{:else}
	<Button href="/practice" onclick={rememberPractice}>
		<span>{m.practiceLabel()}</span>
		{#if dueCount > 0}
			<span class="due">{dueCount > 99 ? '99+' : dueCount}</span>
		{/if}
	</Button>
{/if}

<style>
	.paused {
		display: flex;
		align-items: center;
		height: 31px;
		padding: 0 12px;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.due {
		display: grid;
		place-items: center;
		min-width: 17px;
		height: 17px;
		padding: 0 4px;
		border-radius: var(--radius-pill);
		background: color-mix(in srgb, var(--bg-color) 85%, transparent);
		color: var(--main-color);
		font-size: var(--text-label-sm);
	}
</style>
