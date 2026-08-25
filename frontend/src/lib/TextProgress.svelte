<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import { invalidate } from '$app/navigation';
	import { page } from '$app/state';
	import HoverToken from '$lib/HoverToken.svelte';
	import { buildSegments } from '$lib/segments';
	import TextProcessingChecklist from '$lib/TextProcessingChecklist.svelte';
	import { studyReport } from '$lib/studyReport.svelte';
	import { isPipelineComplete, tokenAnchorId } from '$lib/textReport';
	import { type Text } from '$lib/gen/text/v1/text_pb';

	type Props = {
		textId: string;
		initialText?: Text | null;
		initialContent?: string;
		initialSavedSenses?: Record<string, string>;
		compact?: boolean;
		/** Render the pipeline checklist here instead of leaving it to the
		 *  study panel. Off by default: the panel covers every route that
		 *  mounts this component, and two checklists for one text is worse
		 *  than none. Kept as a prop so a chat bubble can opt back in. */
		inlineChecklist?: boolean;
	};

	let {
		textId,
		initialText = null,
		initialContent = '',
		initialSavedSenses = {},
		compact = false,
		inlineChecklist = false
	}: Props = $props();

	const slotId = $props.id();

	let text = $state<Text | null>(null);
	let savedSenses = $state<Record<string, string>>({});
	let pollInFlight = false;
	let previousContent = $state('');
	let initialized = $state(false);

	const currentText = $derived(text ?? initialText);
	const renderSavedSenses = $derived(initialized ? savedSenses : initialSavedSenses);
	const steps = $derived(currentText?.processingSteps ?? []);
	const pipelineComplete = $derived(isPipelineComplete(steps));
	const analyzed = $derived(currentText !== null && currentText.analyzedAt !== '');
	const content = $derived(currentText?.content || initialContent);
	const segments = $derived(currentText ? buildSegments(currentText.content, currentText.tokens) : []);
	let passageEl = $state<HTMLParagraphElement | undefined>();

	// /vocab/[id]'s contexts use the legacy `#token-<position>` hash. Report
	// chips use `#token-<textId>-<position>` so identical positions in chat
	// replies remain unambiguous. The browser cannot honour either hash on its
	// own when a text is still analyzing, so resolve them after the passage
	// renders and focus the token to open its existing HoverToken card.
	let scrolledToHash = $state('');
	$effect(() => {
		const hash = page.url.hash;
		if (segments.length === 0 || hash === '' || hash === scrolledToHash) return;

		const sourceAwarePrefix = `#token-${textId}-`;
		const sourceAwarePosition = hash.startsWith(sourceAwarePrefix)
			? hash.slice(sourceAwarePrefix.length)
			: null;
		const legacyPosition = /^#token-(\d+)$/.exec(hash)?.[1] ?? null;
		const rawPosition = sourceAwarePosition ?? legacyPosition;
		if (rawPosition === null || !/^\d+$/.test(rawPosition)) return;

		const tokenPosition = Number(rawPosition);
		scrolledToHash = hash;
		tick().then(() => {
			const target = passageEl?.querySelector(`[data-token-position="${tokenPosition}"]`);
			if (!(target instanceof HTMLElement)) return;
			target.scrollIntoView({ block: 'center', behavior: 'auto' });
			target.focus({ preventScroll: true });
			// A brief mark so the eye lands on the right word in a wall of
			// text. Removed on animation end rather than a timer, so the
			// global prefers-reduced-motion block (which collapses the
			// duration) still cleans up.
			target.classList.add('deep-linked');
			target.addEventListener('animationend', () => target.classList.remove('deep-linked'), {
				once: true
			});
		});
	});

	$effect(() => {
		if (initialized) return;
		text = initialText;
		savedSenses = { ...initialSavedSenses };
		previousContent = initialText?.content ?? initialContent;
		initialized = true;
	});

	// Hand this text to the study panel, which aggregates across every
	// TextProgress currently mounted. savedSenses is published as the LIVE
	// object, never a copy -- HoverToken mutates it by reference and the
	// panel's coverage derives from reading its keys. (Before the init
	// effect below runs, it is briefly the raw initialSavedSenses prop rather
	// than a proxy; that resolves within the same first flush.)
	$effect(() => {
		studyReport.publish(slotId, {
			textId,
			tokens: currentText?.tokens ?? [],
			savedSenses: renderSavedSenses,
			steps,
			analyzed
		});
	});

	// onDestroy rather than an effect cleanup: cleanup fires on every re-run,
	// so polling would churn a release/publish pair every two seconds.
	onDestroy(() => studyReport.release(slotId));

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
				savedSenses: Record<string, string>;
			};
			const contentChanged = next.text.content !== previousContent;
			const wasComplete = pipelineComplete;
			text = next.text;
			savedSenses = next.savedSenses;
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

{#if inlineChecklist && currentText}
	<TextProcessingChecklist steps={currentText.processingSteps} />
{/if}

<p bind:this={passageEl} class="passage" class:compact data-text-id={textId}>
	{#if analyzed && currentText && currentText.tokens.length > 0}
		{#each segments as segment, i (i)}
			{#if segment.type === 'token'}
				<HoverToken
					token={segment.token}
					textId={currentText.id}
					savedSenses={renderSavedSenses}
					anchorId={tokenAnchorId(textId, segment.token.position)}
				/>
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
