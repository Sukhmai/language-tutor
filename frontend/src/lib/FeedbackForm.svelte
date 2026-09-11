<script lang="ts">
	import { captureAnalytics, normalizeRoute } from '$lib/analytics';
	import { inputLanguageStore } from '$lib/languageSettings.svelte';
	import { m } from '$lib/paraglide/messages.js';

	type Category = 'bug' | 'idea' | 'confusing' | 'other';
	type Source = 'desktop_menu' | 'mobile_sheet';

	let {
		source,
		initiallyExpanded = false,
		onCancel
	}: { source: Source; initiallyExpanded?: boolean; onCancel?: () => void } = $props();

	let expanded = $state(false);
	let category = $state<Category>('idea');
	let message = $state('');
	let status = $state<'idle' | 'submitting' | 'success' | 'error'>('idle');

	$effect(() => {
		if (initiallyExpanded) expanded = true;
	});

	function openForm() {
		expanded = true;
		status = 'idle';
		captureAnalytics('feedback form opened', {
			language: inputLanguageStore.current,
			source
		});
	}

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		const trimmed = message.trim();
		if (!trimmed || status === 'submitting') return;

		status = 'submitting';
		try {
			const response = await fetch('/api/feedback', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({
					category,
					message: trimmed,
					route: normalizeRoute(window.location.pathname),
					language: inputLanguageStore.current,
					source
				})
			});
			if (!response.ok) {
				status = 'error';
				return;
			}
			message = '';
			status = 'success';
		} catch {
			status = 'error';
			captureAnalytics('feedback submission failed', {
				language: inputLanguageStore.current,
				category,
				source,
				stage: 'browser_request'
			});
		}
	}

	function cancel() {
		expanded = false;
		onCancel?.();
	}
</script>

{#if !expanded}
	<button type="button" class="open-feedback" onclick={openForm}>{m.feedbackOpen()}</button>
{:else if status === 'success'}
	<div class="confirmation" role="status">
		<p>{m.feedbackThanks()}</p>
		<button type="button" onclick={openForm}>{m.feedbackSendAnother()}</button>
	</div>
{:else}
	<form onsubmit={submit}>
		<label>
			<span>{m.feedbackCategoryLabel()}</span>
			<select bind:value={category}>
				<option value="bug">{m.feedbackCategoryBug()}</option>
				<option value="idea">{m.feedbackCategoryIdea()}</option>
				<option value="confusing">{m.feedbackCategoryConfusing()}</option>
				<option value="other">{m.feedbackCategoryOther()}</option>
			</select>
		</label>
		<label>
			<span>{m.feedbackMessageLabel()}</span>
			<textarea
				bind:value={message}
				maxlength="4000"
				required
				rows="4"
				placeholder={m.feedbackMessagePlaceholder()}
			></textarea>
		</label>
		{#if status === 'error'}<p class="error" role="alert">{m.feedbackError()}</p>{/if}
		<div class="actions">
			<button type="button" class="cancel" onclick={cancel}>{m.cancelButton()}</button>
			<button type="submit" class="submit" disabled={!message.trim() || status === 'submitting'}>
				{status === 'submitting' ? m.feedbackSubmitting() : m.feedbackSubmit()}
			</button>
		</div>
	</form>
{/if}

<style>
	.open-feedback {
		width: 100%;
		min-height: 40px;
		padding: 0.55rem 0.7rem;
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		background: var(--bg-color);
		color: var(--text-color);
		font: 0.75rem var(--font-body);
		cursor: pointer;
	}

	.open-feedback:hover,
	.open-feedback:focus-visible,
	button:focus-visible,
	select:focus-visible,
	textarea:focus-visible {
		border-color: var(--main-color);
		outline: 2px solid color-mix(in srgb, var(--main-color) 35%, transparent);
		outline-offset: 1px;
	}

	form,
	label,
	.confirmation {
		display: flex;
		flex-direction: column;
	}

	form {
		gap: 0.65rem;
		margin: 0;
	}

	label {
		gap: 0.3rem;
		color: var(--sub-color);
		font: 0.65rem var(--font-mono);
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}

	select,
	textarea {
		width: 100%;
		box-sizing: border-box;
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		background: var(--bg-color);
		color: var(--text-color);
		font: 0.875rem var(--font-body);
		letter-spacing: 0;
		text-transform: none;
	}

	select {
		min-height: 40px;
		padding: 0 0.55rem;
	}

	textarea {
		min-height: 6.5rem;
		padding: 0.55rem;
		resize: vertical;
	}

	.actions {
		display: flex;
		justify-content: flex-end;
		gap: 0.45rem;
	}

	.actions button,
	.confirmation button {
		min-height: 36px;
		padding: 0 0.7rem;
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		font: 0.68rem var(--font-mono);
		cursor: pointer;
	}

	.cancel,
	.confirmation button {
		background: transparent;
		color: var(--sub-color);
	}

	.submit {
		border-color: var(--main-color) !important;
		background: var(--main-color);
		color: var(--bg-color);
	}

	.submit:disabled {
		cursor: default;
		opacity: 0.45;
	}

	.error,
	.confirmation p {
		margin: 0;
		font: 0.75rem/1.4 var(--font-body);
		letter-spacing: 0;
		text-transform: none;
	}

	.error {
		color: var(--error-color, #e06c75);
	}

	.confirmation {
		align-items: flex-start;
		gap: 0.55rem;
	}
</style>
