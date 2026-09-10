<script lang="ts">
	import { untrack } from 'svelte';
	import { deserialize } from '$app/forms';
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import BrandLockup from '$lib/BrandLockup.svelte';
	import { acctPrompt } from '$lib/acctPrompt.svelte';
	import type { ProbeItem, VocabAbility } from '$lib/gen/vocab/v1/vocab_pb';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// The check is a focused action owned by Vocabulary, so every exit has one
	// predictable parent instead of depending on whichever screen was visited
	// before it.
	const returnHref = '/vocab';

	let items = $state<ProbeItem[]>(untrack(() => data.items));
	let sessionId = $state(untrack(() => data.sessionId));

	// Responses accumulate client-side as the user taps through the whole
	// batch -- one request at the end, not a round trip per item, so the
	// tap feels instant.
	let index = $state(0);
	let responses = $state<{ itemId: string; known: boolean }[]>([]);

	let submitting = $state(false);
	let errorMessage = $state('');

	let sessionDone = $state(false);
	let ability = $state<VocabAbility | undefined>(undefined);
	let newlyKnownWords = $state(0);

	const currentItem = $derived(items[index]);

	async function respond(known: boolean) {
		if (submitting || !currentItem) return;
		responses = [...responses, { itemId: currentItem.itemId, known }];

		if (index + 1 < items.length) {
			index += 1;
			return;
		}

		submitting = true;
		errorMessage = '';

		const formData = new FormData();
		formData.set('sessionId', sessionId);
		for (const r of responses) {
			formData.append('itemId', r.itemId);
			formData.append('known', String(r.known));
		}

		try {
			const response = await fetch('?/submitProbe', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') throw new Error('submit failed');

			const payload = result.data as {
				ability?: VocabAbility;
				newlyKnownWords: number;
				nextRoundItems?: ProbeItem[];
			};

			// A non-final round returns the next batch instead of a result --
			// keep tapping through the same session rather than showing recap.
			if (payload.nextRoundItems && payload.nextRoundItems.length > 0) {
				items = payload.nextRoundItems;
				index = 0;
				responses = [];
				return;
			}

			ability = payload.ability;
			newlyKnownWords = payload.newlyKnownWords;
			sessionDone = true;
		} catch {
			errorMessage = m.assessmentErrorGeneric();
		} finally {
			submitting = false;
		}
	}

	function isTextEntryTarget(target: EventTarget | null) {
		return (
			target instanceof HTMLInputElement ||
			target instanceof HTMLTextAreaElement ||
			(target instanceof HTMLElement && target.isContentEditable)
		);
	}

	function onKeydown(event: KeyboardEvent) {
		if (sessionDone || submitting || !currentItem || event.defaultPrevented || isTextEntryTarget(event.target)) {
			return;
		}

		if (event.key === '1') {
			event.preventDefault();
			void respond(false);
		} else if (event.key === '2') {
			event.preventDefault();
			void respond(true);
		}
	}

	function playAgain() {
		window.location.reload();
	}

	// Finishing the probe is a strong moment to ask a guest to save progress;
	// acctPrompt keeps it from nagging (once per tab, 72h backoff, caps out).
	$effect(() => {
		if (sessionDone && !page.data.hasAccount) {
			acctPrompt.maybeShow({
				hasAccount: false,
				pathname: page.url.pathname,
				threadCount: 0,
				dueCount: 0,
				trigger: 'probe_complete'
			});
		}
	});
</script>

<svelte:head>
	<title>{m.assessmentEyebrow()} · {APP_NAME}</title>
</svelte:head>

<svelte:window onkeydown={onKeydown} />

<div class="stage">
	<a href={returnHref} class="exit">{m.exitLabel()}</a>
	{#if currentItem && !sessionDone && index === 0}
		<!-- The one full-size lockup in the product: the check is the one screen
		     a first-time learner reliably meets before any of their own material
		     exists, so the brand takes the full width of attention -- but only at
		     the entry moment, not once they are tapping through items. -->
		<div class="brand-intro">
			<BrandLockup size={44} wordmarkSize="2.25rem" />
		</div>
	{/if}
	{#if items.length === 0}
		<div class="session-card recap-card">
			<p class="error">{m.assessmentErrorNoItems()}</p>
		</div>
	{:else if sessionDone}
		<div class="session-card recap-card">
			<p class="recap-title">{m.assessmentRecapTitle()}</p>
			<div class="recap-stats">
				<div class="stat">
					<span class="stat-value">{ability?.estimatedRank ?? '--'}</span>
					<span class="stat-label">{m.assessmentRecapRankLabel()}</span>
				</div>
				<div class="stat">
					<span class="stat-value">{newlyKnownWords}</span>
					<span class="stat-label">{m.assessmentRecapNewWordsLabel()}</span>
				</div>
			</div>
			{#if ability}
				<p class="recap-range">
					{m.assessmentRecapRangeNote({ low: ability.estimatedRankLow, high: ability.estimatedRankHigh })}
				</p>
			{/if}
			{#if newlyKnownWords === 0}
				<p class="recap-note">{m.assessmentRecapLowConfidenceNote()}</p>
			{:else}
				<p class="recap-note">{m.assessmentRecapNote()}</p>
			{/if}
			<div class="actions">
				<a href={returnHref} class="action-button">{m.assessmentRecapDoneButton()}</a>
				<button type="button" class="action-button secondary" onclick={playAgain}>
					{m.assessmentRecapAgainButton()}
				</button>
			</div>
		</div>
	{:else if currentItem}
		<p class="item-count">{m.assessmentItemCount({ current: index + 1, total: items.length })}</p>

		<div class="session-card">
			<p class="prompt-form">{currentItem.form}</p>
			<p class="prompt-hint">{m.assessmentPromptKnow()}</p>

			<div class="tap-actions">
				<button
					type="button"
					class="tap-button dont-know"
					disabled={submitting}
					aria-keyshortcuts="1"
					onclick={() => respond(false)}
				>
					<span>{m.assessmentDontKnowButton()}</span>
					<kbd>1</kbd>
				</button>
				<button
					type="button"
					class="tap-button know"
					disabled={submitting}
					aria-keyshortcuts="2"
					onclick={() => respond(true)}
				>
					<span>{m.assessmentKnowButton()}</span>
					<kbd>2</kbd>
				</button>
			</div>

			{#if errorMessage}
				<p class="error">{errorMessage}</p>
			{/if}
		</div>
	{/if}
</div>

<style>
	.stage {
		position: relative;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 1.25rem;
		min-height: 100vh;
		padding: 4rem 1.5rem;
	}

	.brand-intro {
		display: flex;
		justify-content: center;
	}

	.item-count {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.session-card {
		width: 100%;
		max-width: 39rem;
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 0.75rem;
		padding: 2.25rem 2rem;
	}

	.prompt-form {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 2rem;
		text-align: center;
		color: var(--text-color);
	}

	.prompt-hint {
		margin: 0;
		text-align: center;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.02em;
		color: var(--sub-color);
	}

	.tap-actions {
		display: grid;
		grid-template-columns: repeat(2, 1fr);
		gap: 0.75rem;
	}

	.tap-button {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		font-family: var(--font-body);
		font-size: 1rem;
		border-radius: 0.5rem;
		padding: 0.9rem 1rem;
		cursor: pointer;
		text-align: center;
		border: 1px solid var(--sub-color);
		background: var(--bg-color);
		color: var(--text-color);
	}

	.tap-button kbd {
		font-family: var(--font-mono);
		font-size: 0.7rem;
		line-height: 1;
		color: var(--sub-color);
		border: 1px solid currentColor;
		border-radius: 3px;
		padding: 0.15rem 0.3rem;
	}

	.tap-button:disabled {
		cursor: default;
		opacity: 0.6;
	}

	.tap-button.know:hover:not(:disabled) {
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.tap-button.dont-know:hover:not(:disabled) {
		border-color: var(--error-color);
		color: var(--error-color);
	}

	.error {
		margin: 0;
		text-align: center;
		font-family: var(--font-body);
		font-size: 0.85rem;
		color: var(--error-color);
	}

	.actions {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.75rem;
	}

	.action-button {
		align-self: center;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--bg-color);
		background: var(--main-color);
		border: 1px solid var(--main-color);
		border-radius: 4px;
		padding: 0.55rem 1.5rem;
		cursor: pointer;
		text-decoration: none;
	}

	.action-button.secondary {
		color: var(--main-color);
		background: transparent;
	}

	.recap-card {
		text-align: center;
		align-items: center;
	}

	.recap-title {
		margin: 0;
		font-family: var(--font-display);
		font-size: 1.4rem;
		color: var(--text-color);
	}

	.recap-note {
		margin: 0;
		font-family: var(--font-body);
		font-size: 0.85rem;
		color: var(--sub-color);
	}

	.recap-range {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		color: var(--sub-color);
	}

	.recap-stats {
		display: flex;
		gap: 1.75rem;
	}

	.stat {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.2rem;
	}

	.stat-value {
		font-family: var(--font-display);
		font-size: 1.5rem;
		color: var(--main-color);
	}

	.stat-label {
		font-family: var(--font-mono);
		font-size: 0.6rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	/* Exit returns to wherever the study panel was when this session was
	   launched, not a hardcoded '/'. */
	.exit {
		position: absolute;
		top: 1.25rem;
		right: 1.25rem;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--sub-color);
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		padding: 4px 9px;
		text-decoration: none;
	}

	.exit:hover {
		color: var(--error-color);
		border-color: var(--error-color);
	}
</style>
