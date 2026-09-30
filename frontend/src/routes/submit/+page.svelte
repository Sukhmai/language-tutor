<script lang="ts">
	import { enhance } from '$app/forms';
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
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
			<button type="submit" class="submit-button" disabled={submitting}>
				{submitting ? m.submittingButton() : m.submitButton()}
			</button>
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
		font-size: 1.6rem;
		font-weight: 600;
		color: var(--text-color);
	}

	.lede {
		margin: 0;
		font-family: var(--font-body);
		font-size: 0.95rem;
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
		font-size: 1rem;
		line-height: 1.6;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 6px;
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
		font-size: 0.85rem;
		color: var(--error-color);
	}

	.submit-button {
		align-self: center;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--bg-color);
		background: var(--main-color);
		border: 1px solid var(--main-color);
		border-radius: 4px;
		padding: 0.55rem 1.25rem;
		cursor: pointer;
	}

	.submit-button:disabled {
		background: none;
		color: var(--sub-color);
		border-color: var(--sub-color);
		cursor: not-allowed;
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
