<script lang="ts">
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';

	let { dueCount = 0 }: { dueCount?: number } = $props();

	const onPracticeRoute = $derived(page.url.pathname === '/practice');
	const showBadge = $derived(!onPracticeRoute && dueCount > 0);
</script>

<a
	href={onPracticeRoute ? '/' : '/practice'}
	class="practice-trigger"
	class:exit={onPracticeRoute}
	aria-label={onPracticeRoute
		? m.exitPracticeLabel()
		: `${m.practiceLabel()} (${dueCount})`}
>
	{#if onPracticeRoute}
		<svg class="icon" viewBox="0 0 16 16" aria-hidden="true">
			<path
				d="M3.5 3.5 L12.5 12.5 M12.5 3.5 L3.5 12.5"
				stroke="currentColor"
				stroke-width="1.4"
				stroke-linecap="round"
			/>
		</svg>
	{:else}
		<svg class="icon" viewBox="0 0 16 16" aria-hidden="true">
			<rect
				x="2.25"
				y="4.5"
				width="9"
				height="6.5"
				rx="1"
				transform="rotate(-9 6.75 7.75)"
				fill="none"
				stroke="currentColor"
				stroke-width="1"
			/>
			<rect x="4.5" y="3.25" width="9" height="6.5" rx="1" fill="var(--bg-color)" stroke="currentColor" stroke-width="1" />
			<path d="M6.75 6.5 h4.5" stroke="currentColor" stroke-width="0.85" stroke-linecap="round" />
		</svg>
	{/if}
	<span>{onPracticeRoute ? m.exitPracticeLabel() : m.practiceLabel()}</span>
	{#if showBadge}
		<span class="badge">{dueCount > 99 ? '99+' : dueCount}</span>
	{/if}
</a>

<style>
	.practice-trigger {
		position: fixed;
		top: 1rem;
		left: 1rem;
		z-index: 20;
		display: flex;
		align-items: center;
		gap: 0.45rem;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		padding: 0.35rem 0.6rem;
		text-decoration: none;
	}

	.practice-trigger:hover {
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.practice-trigger.exit:hover {
		border-color: var(--error-color);
		color: var(--error-color);
	}

	.icon {
		width: 0.85rem;
		height: 0.85rem;
		flex-shrink: 0;
	}

	.badge {
		display: flex;
		align-items: center;
		justify-content: center;
		min-width: 1.1rem;
		height: 1.1rem;
		padding: 0 0.3rem;
		border-radius: 999px;
		background: var(--main-color);
		color: var(--bg-color);
		font-size: 0.65rem;
		line-height: 1;
	}
</style>
