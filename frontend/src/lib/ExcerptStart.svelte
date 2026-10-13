<script lang="ts">
	import { tick } from 'svelte';
	import { ensureSession, isAnonymous, isPreview } from '$lib/ensureSession';
	import { m } from '$lib/paraglide/messages.js';
	import { EXCERPT_MINUTES, type ExcerptRange } from '$lib/practice/excerpts';
	import Button from '$lib/ui/Button.svelte';

	// Starts a video set on an excerpt (the thread page's startVideoPractice
	// action), or resumes the unfinished one on it. Used by the transcript
	// bracket, the study panel card and the strip under the video.
	let {
		threadId,
		textId,
		excerpt,
		activeSetId,
		variant = 'filled',
		label,
		onstart
	}: {
		threadId: string;
		textId: string;
		excerpt: ExcerptRange;
		activeSetId?: string;
		variant?: 'filled' | 'outline' | 'strip' | 'wide';
		label?: string;
		onstart?: () => void;
	} = $props();

	let form: HTMLFormElement | undefined = $state();

	// filled/strip are the primary action, outline the quieter secondary; wide is
	// the full-width touch CTA.
	const buttonVariant = $derived(variant === 'outline' ? 'secondary' : 'primary');
	const buttonSize = $derived(variant === 'wide' ? 'touch' : 'compact');

	// A first-time visitor has no user yet. Create theirs, let the reader move
	// onto their copy (threadId/textId follow), then submit for real.
	async function onsubmit(event: SubmitEvent) {
		if (!isAnonymous() && !isPreview()) {
			onstart?.();
			return;
		}
		event.preventDefault();
		try {
			await ensureSession();
		} catch {
			return;
		}
		await tick();
		onstart?.();
		form?.submit();
	}
	// Lets a keyboard shortcut (the card's ↵) start the same way a click does.
	export function start() {
		if (activeSetId) {
			window.location.assign(`/practice/video/${activeSetId}`);
			return;
		}
		form?.requestSubmit();
	}
</script>

{#snippet inner(resume: boolean)}
	{#if resume}
		{label ?? m.excerptResume()}
		{#if variant === 'wide'}<kbd>↵</kbd>{/if}
	{:else}
		{label ?? m.excerptPractice()}
		{#if variant === 'wide'}
			<kbd>↵</kbd>
		{:else}
			<span class="minutes">{m.excerptMinutes({ n: EXCERPT_MINUTES })}</span>
		{/if}
	{/if}
{/snippet}

{#if activeSetId}
	<Button
		variant={buttonVariant}
		size={buttonSize}
		full={variant === 'wide'}
		href={`/practice/video/${activeSetId}`}
		data-selection-ui
		onclick={onstart}
	>
		{@render inner(true)}
	</Button>
{:else}
	<form
		bind:this={form}
		method="POST"
		action={`/thread/${threadId}?/startVideoPractice`}
		class="start-form"
		data-selection-ui
		{onsubmit}
	>
		<input type="hidden" name="textId" value={textId} />
		<input type="hidden" name="tokenStart" value={excerpt.tokenStart} />
		<input type="hidden" name="tokenEnd" value={excerpt.tokenEnd} />
		<Button type="submit" variant={buttonVariant} size={buttonSize} full={variant === 'wide'}>
			{@render inner(false)}
		</Button>
	</form>
{/if}

<style>
	.start-form {
		display: contents;
	}

	.minutes {
		opacity: 0.7;
	}
</style>
