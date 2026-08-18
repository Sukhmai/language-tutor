<script lang="ts">
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';

	const onVocabRoute = $derived(page.url.pathname === '/vocab');
</script>

<a
	href={onVocabRoute ? '/' : '/vocab'}
	class="vocab-trigger"
	class:exit={onVocabRoute}
	aria-label={onVocabRoute ? m.exitPracticeLabel() : m.vocabLabel()}
>
	{#if onVocabRoute}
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
			<path
				d="M2.5 3.5 H13.5 M2.5 8 H13.5 M2.5 12.5 H9"
				stroke="currentColor"
				stroke-width="1.3"
				stroke-linecap="round"
			/>
		</svg>
	{/if}
	<span>{onVocabRoute ? m.exitPracticeLabel() : m.vocabLabel()}</span>
</a>

<style>
	.vocab-trigger {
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

	.vocab-trigger:hover {
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.vocab-trigger.exit:hover {
		border-color: var(--error-color);
		color: var(--error-color);
	}

	.icon {
		width: 0.85rem;
		height: 0.85rem;
		flex-shrink: 0;
	}
</style>
