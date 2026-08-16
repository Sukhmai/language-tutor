<script lang="ts">
	import { enhance } from '$app/forms';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { languageDisplayName } from '$lib/languages';
	import { inputLanguageStore, targetLanguageStore } from '$lib/languageSettings.svelte';
	import ChatReplyMessage from '$lib/ChatReplyMessage.svelte';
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

	type ChatTurn = { role: 'user' | 'assistant'; content: string; textId?: string };
	let chatMessages = $state<ChatTurn[]>([]);
	let chatSessionId = $state<string | null>(null);
	let chatInput = $state('');
	let chatSending = $state(false);
	let chatError = $state(false);

	async function sendChatMessage() {
		const content = chatInput.trim();
		if (content === '' || chatSending) return;

		chatMessages.push({ role: 'user', content });
		chatInput = '';
		chatSending = true;
		chatError = false;

		try {
			const response = await fetch('/submit/chat', {
				method: 'POST',
				headers: { 'content-type': 'application/json' },
				body: JSON.stringify({
					sessionId: chatSessionId,
					language: inputLanguageStore.current,
					targetLanguage: targetLanguageStore.current,
					content
				})
			});
			if (!response.ok) throw new Error('chat request failed');
			const data = await response.json();
			chatSessionId = data.sessionId;
			chatMessages.push({
				role: 'assistant',
				content: data.assistantMessage.content,
				textId: data.assistantMessage.textId
			});
		} catch {
			chatError = true;
		} finally {
			chatSending = false;
		}
	}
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
		<div class="panel chat-panel">
			{#if chatMessages.length > 0}
				<div class="chat-transcript">
					{#each chatMessages as turn, i (i)}
						<div class="chat-turn" class:chat-turn-user={turn.role === 'user'}>
							{#if turn.role === 'user'}
								<p class="reply">{turn.content}</p>
							{:else if turn.textId}
								<ChatReplyMessage textId={turn.textId} initialContent={turn.content} />
							{/if}
						</div>
					{/each}
				</div>
			{/if}
			<form
				onsubmit={(e) => {
					e.preventDefault();
					sendChatMessage();
				}}
			>
				<textarea
					bind:value={chatInput}
					class="content-input"
					placeholder={m.chatPlaceholder({ language: inputLanguageName })}
					rows="3"
					disabled={chatSending}
					onkeydown={(e) => {
						if (e.key === 'Enter' && !e.shiftKey) {
							e.preventDefault();
							sendChatMessage();
						}
					}}
				></textarea>
				{#if chatError}
					<p class="error">{m.chatErrorGeneric()}</p>
				{/if}
				<button type="submit" class="submit-button" disabled={chatSending || chatInput.trim() === ''}>
					{chatSending ? m.submittingButton() : m.chatSendButton()}
				</button>
			</form>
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

	.chat-panel {
		gap: 1.25rem;
	}

	.chat-transcript {
		display: flex;
		flex-direction: column;
		gap: 0.85rem;
	}

	.chat-turn {
		display: flex;
	}

	.chat-turn-user {
		justify-content: flex-end;
	}

	.chat-turn-user .reply {
		background: var(--sub-alt-color);
		border-radius: 6px;
		padding: 0.6rem 0.85rem;
		max-width: 80%;
	}

	.chat-turn .reply {
		margin: 0;
		font-family: var(--font-body);
		font-size: 1rem;
		line-height: 1.7;
		white-space: pre-wrap;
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
