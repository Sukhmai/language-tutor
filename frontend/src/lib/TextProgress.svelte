<script lang="ts">
	import { invalidate } from '$app/navigation';
	import HoverToken from '$lib/HoverToken.svelte';
	import { buildSegments } from '$lib/segments';
	import TextProcessingChecklist from '$lib/TextProcessingChecklist.svelte';
	import { ProcessingStepStatus, type Text } from '$lib/gen/text/v1/text_pb';

	type Props = {
		textId: string;
		initialText?: Text | null;
		initialContent?: string;
		initialSavedWords?: Record<string, string>;
		compact?: boolean;
	};

	let {
		textId,
		initialText = null,
		initialContent = '',
		initialSavedWords = {},
		compact = false
	}: Props = $props();

	let text = $state<Text | null>(null);
	let savedLemmas = $state<Record<string, string>>({});
	let pollInFlight = false;
	let previousContent = $state('');
	let initialized = $state(false);

	const currentText = $derived(text ?? initialText);
	const renderSavedLemmas = $derived(initialized ? savedLemmas : initialSavedWords);
	const steps = $derived(currentText?.processingSteps ?? []);
	const pipelineComplete = $derived(
		steps.length > 0 &&
		steps.every(
			(step) =>
				step.status === ProcessingStepStatus.COMPLETE ||
				step.status === ProcessingStepStatus.SKIPPED
		)
	);
	const analyzed = $derived(currentText !== null && currentText.analyzedAt !== '');
	const content = $derived(currentText?.content || initialContent);
	const segments = $derived(currentText ? buildSegments(currentText.content, currentText.tokens) : []);

	$effect(() => {
		if (initialized) return;
		text = initialText;
		savedLemmas = { ...initialSavedWords };
		previousContent = initialText?.content ?? initialContent;
		initialized = true;
	});

	async function poll() {
		if (pollInFlight) return;
		pollInFlight = true;
		try {
			const response = await fetch(`/submit/text/${textId}`, {
				headers: { accept: 'application/json' },
				cache: 'no-store'
			});
			if (!response.ok) return;

			const next = (await response.json()) as {
				text: Text;
				savedWords: Record<string, string>;
			};
			const contentChanged = next.text.content !== previousContent;
			const wasComplete = pipelineComplete;
			text = next.text;
			savedLemmas = next.savedWords;
			previousContent = next.text.content;

			if (contentChanged || (!wasComplete && pipelineComplete)) {
				void invalidate('app:threads');
			}
		} catch {
			// A transient BFF/network failure should not stop the next poll.
		} finally {
			pollInFlight = false;
		}
	}

	$effect(() => {
		const shouldPoll = currentText === null || !pipelineComplete;
		if (!shouldPoll) return;

		void poll();
		const timer = window.setInterval(() => void poll(), 2000);
		return () => window.clearInterval(timer);
	});
</script>

{#if currentText}
	<TextProcessingChecklist steps={currentText.processingSteps} />
{/if}

<p class="passage" class:compact>
	{#if analyzed && currentText && currentText.tokens.length > 0}
		{#each segments as segment, i (i)}
			{#if segment.type === 'token'}
				<HoverToken token={segment.token} textId={currentText.id} savedLemmas={renderSavedLemmas} />
			{:else}
				{segment.text}
			{/if}
		{/each}
	{:else if content}
		{content}
	{/if}
</p>

<style>
	.passage {
		margin: 0;
		font-family: var(--font-body);
		font-size: 1rem;
		line-height: 1.85;
		color: var(--text-color);
		white-space: pre-wrap;
	}

	.passage.compact {
		line-height: 1.7;
	}

</style>
