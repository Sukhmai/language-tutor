<script lang="ts">
	import { enhance } from '$app/forms';
	import { m } from '$lib/paraglide/messages.js';
	import { inputLanguageStore, targetLanguageStore } from '$lib/languageSettings.svelte';
	import type { ActionData } from './$types';

	let { form }: { form: ActionData } = $props();
	let submitting = $state(false);
</script>

<svelte:head>
	<title>{m.newTextEyebrow()}</title>
</svelte:head>

<main>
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
		<input type="hidden" name="language" value={inputLanguageStore.current} />
		<input type="hidden" name="targetLanguage" value={targetLanguageStore.current} />
		<input
			type="url"
			name="url"
			class="content-input url-input"
			placeholder={m.urlPlaceholder()}
			disabled={submitting}
			required
		/>
		{#if form?.message}
			<p class="error">{form.message}</p>
		{/if}
		<button type="submit" class="submit-button" disabled={submitting}>
			{submitting ? m.submittingButton() : m.submitButton()}
		</button>
	</form>
</main>

<style>
	main {
		flex: 1 1 auto;
		min-width: 0;
		max-width: 40rem;
		margin: 0 auto;
		padding: 4rem 1.5rem 6rem;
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
		align-self: flex-start;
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
			padding: 4rem 0 6rem;
		}
	}
</style>
