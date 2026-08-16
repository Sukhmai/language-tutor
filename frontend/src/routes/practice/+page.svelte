<script lang="ts">
	import { deserialize } from '$app/forms';
	import { m } from '$lib/paraglide/messages.js';
	import { CheckResult, type ReviewCard } from '$lib/gen/vocab/v1/vocab_pb';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// Seeded directly (not just in the effect below) so SSR's first paint
	// already has the due cards -- $effect never runs during SSR, so an
	// effect-only assignment would render the empty state until hydration.
	let queue = $state<ReviewCard[]>([...data.cards]);
	$effect(() => {
		// Re-sync if a fresh load() result arrives without a full remount
		// (e.g. a client-side nav back to /practice after finishing a session).
		queue = [...data.cards];
	});
	let answer = $state('');
	let isRetry = $state(false);
	let feedback = $state<'close' | 'wrong' | null>(null);
	let correctAnswer = $state('');
	let submitting = $state(false);
	let errorMessage = $state('');
	let shownAt = $state(Date.now());
	let inputEl: HTMLInputElement | undefined = $state();

	const card = $derived(queue[0] ?? null);
	const done = $derived(feedback === 'wrong' || (feedback === null && correctAnswer !== ''));

	function resetForNextCard() {
		answer = '';
		isRetry = false;
		feedback = null;
		correctAnswer = '';
		errorMessage = '';
		shownAt = Date.now();
		inputEl?.focus();
	}

	function advance() {
		queue = queue.slice(1);
		resetForNextCard();
	}

	async function submit() {
		if (!card || submitting || answer.trim() === '') return;
		submitting = true;
		errorMessage = '';

		const formData = new FormData();
		formData.set('userWordId', card.word?.id ?? '');
		formData.set('answer', answer);
		formData.set('isRetry', String(isRetry));
		formData.set('latencyMs', String(Date.now() - shownAt));

		try {
			const response = await fetch('?/submitAnswer', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') {
				throw new Error('submit failed');
			}

			const { result: checkResult, correctAnswer: revealed } = result.data as {
				result: CheckResult;
				correctAnswer?: string;
			};

			if (checkResult === CheckResult.CLOSE && !isRetry) {
				feedback = 'close';
				answer = '';
				isRetry = true;
				inputEl?.focus();
				return;
			}

			if (checkResult === CheckResult.EXACT) {
				feedback = null;
				correctAnswer = answer; // non-empty sentinel so `done` flips true
			} else {
				feedback = 'wrong';
				correctAnswer = revealed ?? '';
			}
		} catch {
			errorMessage = m.practiceErrorGeneric();
		} finally {
			submitting = false;
		}
	}
</script>

<svelte:head>
	<title>{m.practiceEyebrow()}</title>
</svelte:head>

<main>
	<div class="header-row">
		<p class="eyebrow">{m.practiceEyebrow()}</p>
		{#if card}
			<p class="remaining">{m.practiceRemainingCount({ count: queue.length })}</p>
		{/if}
	</div>
	<hr />

	{#if !card}
		<p class="empty">{m.practiceEmptyState()}</p>
	{:else}
		<form
			onsubmit={(e) => {
				e.preventDefault();
				if (done) {
					advance();
				} else {
					submit();
				}
			}}
		>
			<p class="sentence">
				{card.snippetBefore}<span class="blank">
					{#if done}
						<span class="revealed" class:wrong={feedback === 'wrong'}>{correctAnswer}</span>
					{:else}
						<input
							bind:this={inputEl}
							bind:value={answer}
							type="text"
							autocomplete="off"
							autocapitalize="off"
							spellcheck="false"
							disabled={submitting}
							placeholder={m.practiceAnswerPlaceholder()}
						/>
					{/if}
				</span>{card.snippetAfter}
			</p>

			{#if feedback === 'close'}
				<p class="hint">{m.practiceCloseRetry()}</p>
			{:else if feedback === 'wrong'}
				<p class="hint wrong">{m.practiceCorrectAnswer({ answer: correctAnswer })}</p>
			{/if}

			{#if errorMessage}
				<p class="error">{errorMessage}</p>
			{/if}

			<button type="submit" class="action-button" disabled={submitting || (!done && answer.trim() === '')}>
				{done ? m.practiceNextButton() : m.practiceCheckButton()}
			</button>
		</form>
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

	.header-row {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
	}

	.eyebrow {
		margin: 0 0 0.75rem;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.remaining {
		margin: 0 0 0.75rem;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		color: var(--sub-color);
	}

	hr {
		margin: 0 0 2.5rem;
		border: none;
		border-top: 1px solid var(--sub-color);
		opacity: 0.35;
	}

	.empty {
		font-family: var(--font-display);
		font-style: italic;
		color: var(--sub-color);
	}

	form {
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}

	.sentence {
		margin: 0;
		font-family: var(--font-body);
		font-size: 1.3rem;
		line-height: 1.9;
	}

	.blank {
		display: inline-block;
	}

	.sentence input {
		font-family: var(--font-body);
		font-size: 1.3rem;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: none;
		border-bottom: 2px solid var(--main-color);
		padding: 0 0.3rem;
		width: 10rem;
		max-width: 40vw;
	}

	.sentence input:focus {
		outline: none;
		border-bottom-color: var(--caret-color);
	}

	.sentence input::placeholder {
		font-size: 0.85rem;
		color: var(--sub-color);
	}

	.revealed {
		font-weight: 600;
		color: var(--main-color);
		border-bottom: 2px solid var(--main-color);
		padding: 0 0.2rem;
	}

	.revealed.wrong {
		color: var(--error-color);
		border-bottom-color: var(--error-color);
	}

	.hint {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.8rem;
		color: var(--sub-color);
	}

	.hint.wrong {
		color: var(--error-color);
	}

	.error {
		margin: 0;
		font-family: var(--font-body);
		font-size: 0.85rem;
		color: var(--error-color);
	}

	.action-button {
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

	.action-button:disabled {
		background: none;
		color: var(--sub-color);
		border-color: var(--sub-color);
		cursor: not-allowed;
	}
</style>
