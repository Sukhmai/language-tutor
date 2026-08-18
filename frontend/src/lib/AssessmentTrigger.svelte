<script lang="ts">
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';

	const onAssessmentRoute = $derived(page.url.pathname === '/assessment');
</script>

<a
	href={onAssessmentRoute ? '/' : '/assessment'}
	class="assessment-trigger"
	class:exit={onAssessmentRoute}
	aria-label={onAssessmentRoute ? m.exitPracticeLabel() : m.assessmentLabel()}
>
	{#if onAssessmentRoute}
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
				d="M3 12.5 L3 8 M6.5 12.5 L6.5 5 M10 12.5 L10 9.5 M13 12.5 L13 3"
				stroke="currentColor"
				stroke-width="1.3"
				stroke-linecap="round"
			/>
		</svg>
	{/if}
	<span>{onAssessmentRoute ? m.exitPracticeLabel() : m.assessmentLabel()}</span>
</a>

<style>
	.assessment-trigger {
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

	.assessment-trigger:hover {
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.assessment-trigger.exit:hover {
		border-color: var(--error-color);
		color: var(--error-color);
	}

	.icon {
		width: 0.85rem;
		height: 0.85rem;
		flex-shrink: 0;
	}
</style>
