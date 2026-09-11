<script lang="ts">
	import { captureAnalytics } from '$lib/analytics';
	import FeedbackForm from '$lib/FeedbackForm.svelte';
	import { inputLanguageStore } from '$lib/languageSettings.svelte';
	import { m } from '$lib/paraglide/messages.js';

	let open = $state(false);
	let rootEl: HTMLDivElement | undefined = $state();

	function toggle() {
		open = !open;
		if (open) {
			captureAnalytics('feedback form opened', {
				language: inputLanguageStore.current,
				source: 'desktop_menu'
			});
		}
	}

	function onWindowClick(event: MouseEvent) {
		if (open && rootEl && !rootEl.contains(event.target as Node)) open = false;
	}

	function onKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') open = false;
	}
</script>

<svelte:window onclick={onWindowClick} onkeydown={onKeydown} />

<div class="feedback-menu" bind:this={rootEl}>
	<button
		type="button"
		class="trigger"
		aria-haspopup="dialog"
		aria-expanded={open}
		onclick={toggle}
	>
		{m.feedbackLabel()}
	</button>
	{#if open}
		<div class="menu" role="dialog" aria-label={m.feedbackLabel()}>
			<FeedbackForm source="desktop_menu" initiallyExpanded onCancel={() => (open = false)} />
		</div>
	{/if}
</div>

<style>
	.feedback-menu {
		position: relative;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}

	.trigger {
		padding: 0.2rem 0.15rem;
		border: none;
		background: none;
		color: var(--sub-color);
		font: inherit;
		letter-spacing: inherit;
		text-transform: inherit;
		cursor: pointer;
		transition: color 150ms ease;
	}

	.trigger:hover,
	.trigger:focus-visible,
	.trigger[aria-expanded='true'] {
		color: var(--main-color);
	}

	.trigger:focus-visible {
		outline: 2px solid var(--main-color);
		outline-offset: 2px;
	}

	.menu {
		position: absolute;
		right: 0;
		bottom: calc(100% + 0.35rem);
		width: min(18rem, calc(100vw - 2rem));
		padding: 0.75rem;
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		background: var(--sub-alt-color);
		box-shadow: 0 8px 24px rgba(0, 0, 0, 0.35);
		text-align: left;
	}

	@media (prefers-reduced-motion: reduce) {
		.trigger {
			transition: none;
		}
	}
</style>
