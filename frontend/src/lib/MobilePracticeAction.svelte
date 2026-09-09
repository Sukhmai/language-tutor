<script lang="ts">
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { rememberReturnTo } from '$lib/returnTo';

	let { dueCount = 0, paused = false }: { dueCount?: number; paused?: boolean } = $props();

	function rememberPractice() {
		rememberReturnTo(page.url.pathname + page.url.search);
	}
</script>

{#if paused}
	<span class="paused">{m.readerPausedLabel()}</span>
{:else}
	<a href="/practice" class="practice" onclick={rememberPractice}>
		<span>{m.practiceLabel()}</span>
		{#if dueCount > 0}
			<span class="due">{dueCount > 99 ? '99+' : dueCount}</span>
		{/if}
	</a>
{/if}

<style>
	.practice,
	.paused {
		display: flex;
		align-items: center;
		height: 34px;
		padding: 0 12px;
		border-radius: 999px;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.08em;
		text-transform: uppercase;
	}

	.practice {
		gap: 6px;
		border: 1px solid var(--main-color);
		background: var(--main-color);
		color: var(--bg-color);
		text-decoration: none;
	}

	.paused {
		border: 1px solid var(--sub-color);
		background: transparent;
		color: var(--sub-color);
	}

	.due {
		display: grid;
		place-items: center;
		min-width: 17px;
		height: 17px;
		padding: 0 4px;
		border-radius: 999px;
		background: color-mix(in srgb, var(--bg-color) 85%, transparent);
		color: var(--main-color);
		font-size: 9px;
	}
</style>
