<script lang="ts">
	import { enhance } from '$app/forms';
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import Button from '$lib/ui/Button.svelte';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { languageDisplayName } from '$lib/languages';
	import type { ActionData } from './$types';

	let { form }: { form: ActionData } = $props();
	let submitting = $state(false);

	// The pair is always the active course, chosen from the rail lockup.
	const active = $derived(page.data.course.active);
	const languageLabel = $derived(languageDisplayName(active.language, getLocale()));
</script>

<svelte:head>
	<title>{m.newTextHeading()} · {APP_NAME}</title>
</svelte:head>

<main>
	<div class="panel">
		<header class="intro">
			<h1>{m.newTextHeading()}</h1>
			<p class="lede">{m.newTextIntroCourse({ language: languageLabel })}</p>
		</header>

		<form
			method="POST"
			action="?/submitUrl"
			use:enhance={() => {
				submitting = true;
				return async ({ update }) => {
					await update();
					submitting = false;
				};
			}}
		>
			<input
				type="url"
				name="url"
				class="content-input url-input"
				placeholder={m.urlPlaceholder()}
				disabled={submitting}
				required
			/>

			<input type="hidden" name="language" value={active.language} />
			<input type="hidden" name="targetLanguage" value={active.targetLanguage} />

			{#if form?.message}
				<p class="error">{form.message}</p>
			{/if}
			<div class="submit-row">
				<Button type="submit" disabled={submitting}>
					{submitting ? m.submittingButton() : m.submitButton()}
				</Button>
			</div>
		</form>
	</div>
</main>

<style>
	main {
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		justify-content: center;
		min-height: 100vh;
		padding: 2rem 1.5rem;
	}

	.panel {
		width: 100%;
		max-width: 40rem;
		margin: 0 auto;
	}

	.intro {
		margin-bottom: 1.75rem;
	}

	h1 {
		margin: 0 0 0.6rem;
		font-family: var(--font-display);
		font-size: var(--text-title-md);
		font-weight: 600;
		color: var(--text-color);
	}

	.lede {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body);
		line-height: 1.55;
		color: var(--sub-color);
	}

	form {
		display: flex;
		flex-direction: column;
		gap: 0.85rem;
	}

	.content-input {
		width: 100%;
		font-family: var(--font-body);
		font-size: var(--text-body);
		line-height: 1.6;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		padding: 0.75rem 0.9rem;
		resize: none;
		overflow-y: auto;
		min-height: 8rem;
		max-height: 60vh;
	}

	.url-input {
		min-height: 0;
		height: auto;
		padding: 0.65rem 0.9rem;
	}

	.content-input::placeholder {
		color: var(--sub-color);
	}

	.content-input:focus {
		outline: none;
		border-color: var(--main-color);
	}

	.error {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		color: var(--error-color);
	}

	.submit-row {
		display: flex;
		justify-content: center;
	}

	@media (max-width: 700px) {
		main {
			/* Center in the gap between the 44px fixed top bar and the fixed
			   bottom nav, rather than the full viewport. */
			min-height: calc(100vh - 44px - env(safe-area-inset-top, 0));
			padding: 2rem 1.25rem;
			padding-bottom: calc(2rem + var(--app-nav-mobile-height));
		}
	}
</style>
