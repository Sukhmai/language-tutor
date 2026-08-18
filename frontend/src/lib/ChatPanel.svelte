<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import ChatReplyMessage from '$lib/ChatReplyMessage.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { languageDisplayName } from '$lib/languages';
	import { inputLanguageStore, targetLanguageStore } from '$lib/languageSettings.svelte';
	import { autogrow } from '$lib/autogrow';

	type ChatTurn = { role: 'user' | 'assistant'; content: string; textId?: string };

	const responseLengthMin = 1;
	const responseLengthMax = 25;
	const responseLengthTicks = [1, 5, 10, 15, 20, 25];

	let {
		threadId: initialThreadId = null,
		initialMessages = []
	}: { threadId?: string | null; initialMessages?: ChatTurn[] } = $props();

	const inputLanguageName = $derived(languageDisplayName(inputLanguageStore.current, getLocale()));

	let chatMessages = $state<ChatTurn[]>(initialMessages);
	let threadId = $state<string | null>(initialThreadId);
	let chatInput = $state('');
	let chatSending = $state(false);
	let chatError = $state(false);
	let responseLength = $state(3);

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
					threadId,
					language: inputLanguageStore.current,
					targetLanguage: targetLanguageStore.current,
					content,
					responseLength
				})
			});
			if (!response.ok) throw new Error('chat request failed');
			const data = await response.json();
			threadId = data.threadId;
			chatMessages.push({
				role: 'assistant',
				content: data.assistantMessage.content,
				textId: data.assistantMessage.textId
			});
			invalidateAll();
		} catch {
			chatError = true;
		} finally {
			chatSending = false;
		}
	}
</script>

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
			disabled={chatSending}
			use:autogrow={chatInput}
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
		<div class="controls-row">
			<div class="response-length">
				<label for="response-length-slider">
					{m.chatResponseLengthLabel({ sentences: responseLength })}
				</label>
				<div class="slider-track">
					<input
						id="response-length-slider"
						type="range"
						min={responseLengthMin}
						max={responseLengthMax}
						bind:value={responseLength}
					/>
					<div class="ticks" aria-hidden="true">
						{#each responseLengthTicks as t (t)}
							{@const pct = (t - responseLengthMin) / (responseLengthMax - responseLengthMin)}
							<span
								class="tick"
								style="left: calc({pct} * (100% - var(--thumb-size)) + var(--thumb-size) / 2)"
							>
								<span class="tick-mark"></span>
								<span class="tick-value">{t}</span>
							</span>
						{/each}
					</div>
				</div>
			</div>
			<button type="submit" class="submit-button" disabled={chatSending || chatInput.trim() === ''}>
				{chatSending ? m.submittingButton() : m.chatSendButton()}
			</button>
		</div>
	</form>
</div>

<style>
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
		min-height: 4.5rem;
		max-height: 60vh;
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

	.error {
		margin: 0;
		font-family: var(--font-body);
		font-size: 0.85rem;
		color: var(--error-color);
	}

	.controls-row {
		display: flex;
		align-items: flex-end;
		gap: 1.5rem;
		margin-top: 0.4rem;
	}

	.response-length {
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.response-length label {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.02em;
		color: var(--sub-color);
	}

	.slider-track {
		--thumb-size: 16px;
		position: relative;
	}

	.response-length input[type='range'] {
		width: 100%;
		margin: 0;
		accent-color: var(--main-color);
	}

	.response-length input[type='range']::-webkit-slider-thumb {
		width: var(--thumb-size);
		height: var(--thumb-size);
	}

	.response-length input[type='range']::-moz-range-thumb {
		width: var(--thumb-size);
		height: var(--thumb-size);
	}

	.ticks {
		position: relative;
		height: 1.4rem;
		margin-top: 0.2rem;
	}

	.tick {
		position: absolute;
		top: 0;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.25rem;
		transform: translateX(-50%);
	}

	.tick-mark {
		width: 1px;
		height: 0.35rem;
		background: var(--sub-color);
		opacity: 0.5;
	}

	.tick-value {
		font-family: var(--font-mono);
		font-size: 0.65rem;
		color: var(--sub-color);
		opacity: 0.7;
	}

	.submit-button {
		flex: 0 0 auto;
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
