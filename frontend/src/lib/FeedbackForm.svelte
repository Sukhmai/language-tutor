<script lang="ts">
	import { captureAnalytics, normalizeRoute } from '$lib/analytics';
	import { activeCourse } from '$lib/course';
	import { m } from '$lib/paraglide/messages.js';
	import Button from '$lib/ui/Button.svelte';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';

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
			language: activeCourse().language,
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
					language: activeCourse().language,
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
				language: activeCourse().language,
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
	<Button variant="secondary" full onclick={openForm}>{m.feedbackOpen()}</Button>
{:else if status === 'success'}
	<div class="confirmation" role="status">
		<p>{m.feedbackThanks()}</p>
		<Button variant="secondary" onclick={openForm}>{m.feedbackSendAnother()}</Button>
	</div>
{:else}
	<form onsubmit={submit}>
		<label>
			<Eyebrow as="span">{m.feedbackCategoryLabel()}</Eyebrow>
			<select bind:value={category}>
				<option value="bug">{m.feedbackCategoryBug()}</option>
				<option value="idea">{m.feedbackCategoryIdea()}</option>
				<option value="confusing">{m.feedbackCategoryConfusing()}</option>
				<option value="other">{m.feedbackCategoryOther()}</option>
			</select>
		</label>
		<label>
			<Eyebrow as="span">{m.feedbackMessageLabel()}</Eyebrow>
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
			<Button variant="ghost" onclick={cancel}>{m.cancelButton()}</Button>
			<Button type="submit" disabled={!message.trim() || status === 'submitting'}>
				{status === 'submitting' ? m.feedbackSubmitting() : m.feedbackSubmit()}
			</Button>
		</div>
	</form>
{/if}

<style>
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
	}

	select,
	textarea {
		width: 100%;
		box-sizing: border-box;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: var(--text-body);
	}

	select:focus,
	textarea:focus {
		outline: none;
		border-color: var(--main-color);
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

	.error,
	.confirmation p {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
		line-height: 1.4;
	}

	.error {
		color: var(--error-color);
	}

	.confirmation {
		align-items: flex-start;
		gap: 0.55rem;
	}
</style>
