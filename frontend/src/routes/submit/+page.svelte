<script lang="ts">
	import { enhance } from '$app/forms';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { languageDisplayName } from '$lib/languages';
	import { inputLanguageStore, targetLanguageStore } from '$lib/languageSettings.svelte';
	import ChatPanel from '$lib/ChatPanel.svelte';
	import { autogrow } from '$lib/autogrow';
	import type { ActionData } from './$types';

	let { form }: { form: ActionData } = $props();

	type Source = 'text' | 'url' | 'file' | 'chat';
	const sources: { id: Source; label: () => string; soon?: boolean }[] = [
		{ id: 'text', label: m.sourceTextLabel },
		{ id: 'url', label: m.sourceUrlLabel },
		{ id: 'file', label: m.sourceFileLabel, soon: true },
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
	<div class="tabs" role="tablist">
		{#each sources as s (s.id)}
			<button
				type="button"
				class="tab"
				class:active={source === s.id}
				class:soon={s.soon}
				role="tab"
				aria-selected={source === s.id}
				onclick={() => (source = s.id)}
			>
				{s.label()}
				{#if s.soon}<span class="soon-tag">{m.comingSoonNote()}</span>{/if}
			</button>
		{/each}
	</div>

	{#if source === 'text'}
		<form
			method="POST"
			action="?/submitText"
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
				disabled={submitting}
				use:autogrow
			></textarea>
			{#if form?.message}
				<p class="error">{form.message}</p>
			{/if}
			<button type="submit" class="submit-button" disabled={submitting}>
				{submitting ? m.submittingButton() : m.submitButton()}
			</button>
		</form>
	{:else if source === 'url'}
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
			/>
			{#if form?.message}
				<p class="error">{form.message}</p>
			{/if}
			<button type="submit" class="submit-button" disabled={submitting}>
				{submitting ? m.submittingButton() : m.submitButton()}
			</button>
		</form>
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
		<ChatPanel />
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

	.tabs {
		display: flex;
		flex-wrap: wrap;
		gap: 1.75rem;
		margin-bottom: 2rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.tab {
		display: flex;
		align-items: baseline;
		gap: 0.4rem;
		margin-bottom: -1px;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		color: var(--sub-color);
		background: none;
		border: none;
		border-bottom: 2px solid transparent;
		padding: 0 0 0.6rem;
		cursor: pointer;
	}

	.tab:hover {
		color: var(--text-color);
	}

	.tab.active {
		color: var(--main-color);
		border-bottom-color: var(--sub-color);
	}

	.tab.soon {
		opacity: 0.5;
	}

	.tab.soon:hover {
		opacity: 0.8;
	}

	.tab.soon.active {
		border-bottom-color: var(--sub-color);
	}

	.soon-tag {
		font-size: 0.6rem;
		letter-spacing: 0.05em;
		text-transform: none;
		color: var(--sub-color);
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
