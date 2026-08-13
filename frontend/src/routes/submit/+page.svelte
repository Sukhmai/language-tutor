<script lang="ts">
	import { enhance } from '$app/forms';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { languageDisplayName } from '$lib/languages';
	import { inputLanguageStore, targetLanguageStore } from '$lib/languageSettings.svelte';
	import type { ActionData } from './$types';

	let { form }: { form: ActionData } = $props();

	type Source = 'text' | 'url' | 'file' | 'chat';
	const sources: { id: Source; label: () => string }[] = [
		{ id: 'text', label: m.sourceTextLabel },
		{ id: 'url', label: m.sourceUrlLabel },
		{ id: 'file', label: m.sourceFileLabel },
		{ id: 'chat', label: m.sourceChatLabel }
	];

	let source = $state<Source>('text');
	let submitting = $state(false);

	const inputLanguageName = $derived(languageDisplayName(inputLanguageStore.current, getLocale()));
</script>

<svelte:head>
	<title>{m.newTextEyebrow()}</title>
</svelte:head>

<main>
	<p class="eyebrow">{m.newTextEyebrow()}</p>
	<hr />

	<div class="chips" role="tablist">
		{#each sources as s (s.id)}
			<button
				type="button"
				class="chip"
				class:active={source === s.id}
				role="tab"
				aria-selected={source === s.id}
				onclick={() => (source = s.id)}
			>
				{s.label()}
			</button>
		{/each}
	</div>

	{#if source === 'text'}
		<form
			method="POST"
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
			<textarea
				name="content"
				class="content-input"
				placeholder={m.textPlaceholder({ language: inputLanguageName })}
				rows="12"
				disabled={submitting}
			></textarea>
			{#if form?.message}
				<p class="error">{form.message}</p>
			{/if}
			<button type="submit" class="submit-button" disabled={submitting}>
				{submitting ? m.submittingButton() : m.submitButton()}
			</button>
		</form>
	{:else if source === 'url'}
		<div class="panel">
			<input type="url" class="content-input" placeholder={m.urlPlaceholder()} />
			<p class="coming-soon">{m.comingSoonNote()}</p>
			<button type="button" class="submit-button" disabled>{m.submitButton()}</button>
		</div>
	{:else if source === 'file'}
		<div class="panel">
			<label class="file-drop">
				<input type="file" />
				<span>{m.chooseFilePrompt()}</span>
			</label>
			<p class="coming-soon">{m.comingSoonNote()}</p>
			<button type="button" class="submit-button" disabled>{m.submitButton()}</button>
		</div>
	{:else}
		<div class="panel">
			<textarea class="content-input" placeholder={m.chatPlaceholder()} rows="6"></textarea>
			<p class="coming-soon">{m.comingSoonNote()}</p>
			<button type="button" class="submit-button" disabled>{m.submitButton()}</button>
		</div>
	{/if}
</main>

<style>
	main {
		flex: 1 1 auto;
		min-width: 0;
		max-width: 40rem;
		margin: 0 auto;
		padding: 4rem 1.5rem 6rem;
	}

	.eyebrow {
		margin: 0 0 0.75rem;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	hr {
		margin: 0 0 2.5rem;
		border: none;
		border-top: 1px solid var(--sub-color);
		opacity: 0.35;
	}

	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
		margin-bottom: 1.5rem;
	}

	.chip {
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 999px;
		padding: 0.4rem 0.9rem;
		cursor: pointer;
	}

	.chip:hover {
		border-color: var(--main-color);
	}

	.chip.active {
		background: color-mix(in srgb, var(--main-color) 20%, transparent);
		border-color: var(--main-color);
		color: var(--main-color);
	}

	form,
	.panel {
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
		resize: vertical;
	}

	.content-input::placeholder {
		color: var(--sub-color);
	}

	.content-input:focus {
		outline: none;
		border-color: var(--main-color);
	}

	.file-drop {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		padding: 2.5rem 1rem;
		border: 1px dashed var(--sub-color);
		border-radius: 6px;
		color: var(--sub-color);
		font-family: var(--font-body);
		cursor: pointer;
	}

	.file-drop:hover {
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.coming-soon {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 0.85rem;
		color: var(--sub-color);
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
</style>
