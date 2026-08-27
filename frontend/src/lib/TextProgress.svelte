<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import { invalidate } from '$app/navigation';
	import { page } from '$app/state';
	import HoverToken from '$lib/HoverToken.svelte';
	import SelectionRibbon from '$lib/SelectionRibbon.svelte';
	import ShadowFocus from '$lib/ShadowFocus.svelte';
	import AskTakeover from '$lib/AskTakeover.svelte';
	import { buildSegments } from '$lib/segments';
	import { studyReport } from '$lib/studyReport.svelte';
	import { selection, selectedText, type SelectionRect } from '$lib/selection.svelte';
	import { isPipelineComplete, tokenAnchorId } from '$lib/textReport';
	import { type Text } from '$lib/gen/text/v1/text_pb';

	type Props = {
		textId: string;
		initialText?: Text | null;
		initialSavedSenses?: Record<string, string>;
		threadTitle?: string;
	};

	let {
		textId,
		initialText = null,
		initialSavedSenses = {},
		threadTitle = ''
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
	const content = $derived(currentText?.content ?? '');
	const segments = $derived(currentText ? buildSegments(currentText.content, currentText.tokens) : []);
	let passageEl = $state<HTMLParagraphElement | undefined>();

	// /vocab/[id]'s contexts use the legacy `#token-<position>` hash. Report
	// chips use `#token-<textId>-<position>` so identical positions across
	// passages remain unambiguous. The browser cannot honour either hash on its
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
		previousContent = initialText?.content ?? '';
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

	// --- Multi-word selection ---------------------------------------------
	// This is the only component that sees the whole passage and its token
	// list, so it owns the selection listeners and hosts the ribbon (handoff).
	// The listeners live on the three-column shell, not just the passage <p>,
	// so a drag can begin anywhere in the centre band the way native text
	// selection does; the token under the pointer is resolved per-event.

	function tokenPositionAt(target: EventTarget | null): number | null {
		const el = target instanceof Element ? target.closest('.token') : null;
		if (!(el instanceof HTMLElement) || el.dataset.tokenPosition === undefined) return null;
		const pos = Number(el.dataset.tokenPosition);
		return Number.isFinite(pos) ? pos : null;
	}

	function measure(lo: number, hi: number): SelectionRect | null {
		const main = passageEl?.closest('main');
		const first = passageEl?.querySelector(`[data-token-position="${lo}"]`);
		const last = passageEl?.querySelector(`[data-token-position="${hi}"]`);
		if (!main || !(first instanceof HTMLElement) || !(last instanceof HTMLElement)) return null;
		const mr = main.getBoundingClientRect();
		const f = first.getBoundingClientRect();
		const l = last.getBoundingClientRect();
		return {
			centreX: (f.left + l.right) / 2 - mr.left,
			lastLineBottom: l.bottom - mr.top,
			firstLineTop: f.top - mr.top,
			height: l.bottom - f.top,
			columnWidth: mr.width
		};
	}

	let lastOverPosition = -1;

	function onPassageMouseDown(event: MouseEvent) {
		if (event.button !== 0) return;
		const el = event.target instanceof Element ? event.target : null;
		// Mousedowns on the ribbon / a takeover, or on either rail, are not the
		// start of a new selection.
		if (el?.closest('[data-selection-ui]') || el?.closest('.sidebar, [data-study-panel]')) return;
		// A stray native highlight (from a drag that began outside the shell,
		// where user-select: none never applied) does not collapse on its own
		// when the click lands in the reader -- clear it so a dismiss click
		// actually dismisses.
		window.getSelection()?.removeAllRanges();
		// A new drag wipes any open card / takeover before it starts. It arms
		// even when it begins in the margins around the text -- the first word
		// the pointer crosses becomes the anchor.
		selection.clear();
		selection.begin(textId, tokenPositionAt(event.target));
	}

	function onPassageMouseOver(event: MouseEvent) {
		if (!selection.dragging) return;
		const pos = tokenPositionAt(event.target);
		if (pos === null || pos === lastOverPosition) return;
		lastOverPosition = pos;
		selection.extend(pos);
	}

	function onPassageMouseUp() {
		if (!selection.dragging) return;
		lastOverPosition = -1;
		selection.resolve(currentText?.tokens ?? [], measure);
	}

	function onPassageMouseLeave() {
		selection.cancelDrag();
	}

	// Bind to the three-column shell, not just the passage <p>, so a drag can
	// begin anywhere in the centre band -- the text, its margins, and the
	// gutters out to the rails. onPassageMouseDown filters out the rails and
	// the selection UI itself. Falls back to <main> if the shell class moves.
	$effect(() => {
		const surface = passageEl?.closest<HTMLElement>('.three-column-layout') ?? passageEl?.closest('main');
		if (!surface) return;
		surface.addEventListener('mousedown', onPassageMouseDown, true);
		surface.addEventListener('mouseover', onPassageMouseOver);
		surface.addEventListener('mouseup', onPassageMouseUp);
		surface.addEventListener('mouseleave', onPassageMouseLeave);
		return () => {
			surface.removeEventListener('mousedown', onPassageMouseDown, true);
			surface.removeEventListener('mouseover', onPassageMouseOver);
			surface.removeEventListener('mouseup', onPassageMouseUp);
			surface.removeEventListener('mouseleave', onPassageMouseLeave);
		};
	});

	// Suppress the browser's own text highlight across the shell while a token
	// drag is live, so it does not fight the token-boundary highlight.
	$effect(() => {
		const surface = passageEl?.closest<HTMLElement>('.three-column-layout') ?? passageEl?.closest('main');
		if (!(surface instanceof HTMLElement)) return;
		surface.style.userSelect = selection.dragging ? 'none' : '';
		return () => {
			surface.style.userSelect = '';
		};
	});

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && selection.textId === textId) selection.clear();
	}

	const selectionAnnouncement = $derived(
		selection.range && selection.textId === textId && currentText
			? selectedText(currentText.content, currentText.tokens, selection.range)
			: ''
	);
</script>

<svelte:window onkeydown={onWindowKeydown} />

<p
	bind:this={passageEl}
	class="passage"
	class:selecting={selection.dragging}
	data-text-id={textId}
>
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

{#if currentText && selection.textId === textId}
	{#if selection.range && !selection.askOpen && !selection.focusOpen}
		<SelectionRibbon
			{textId}
			content={currentText.content}
			tokens={currentText.tokens}
			savedSenses={renderSavedSenses}
		/>
	{/if}
	{#if selection.focusOpen}
		<ShadowFocus {textId} content={currentText.content} tokens={currentText.tokens} />
	{/if}
	{#if selection.askOpen}
		<AskTakeover
			{textId}
			content={currentText.content}
			tokens={currentText.tokens}
			{threadTitle}
		/>
	{/if}
{/if}

<p class="sr-only" aria-live="polite">{selectionAnnouncement}</p>

<style>
	.passage {
		margin: 0;
		font-family: var(--font-body);
		font-size: 1rem;
		line-height: 1.85;
		color: var(--text-color);
		white-space: pre-wrap;
	}

	/* While dragging a selection, keep the browser's own highlight from
	   fighting the token-boundary highlight. */
	.passage.selecting {
		user-select: none;
	}

	.sr-only {
		position: absolute;
		width: 1px;
		height: 1px;
		margin: -1px;
		padding: 0;
		border: 0;
		clip-path: inset(50%);
		overflow: hidden;
		white-space: nowrap;
	}
</style>
