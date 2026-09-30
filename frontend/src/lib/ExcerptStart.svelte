<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import { EXCERPT_MINUTES, type ExcerptRange } from '$lib/practice/excerpts';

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
	// Lets a keyboard shortcut (the card's ↵) start the same way a click does.
	export function start() {
		if (activeSetId) {
			window.location.assign(`/practice/video/${activeSetId}`);
			return;
		}
		form?.requestSubmit();
	}
</script>

{#if activeSetId}
	<a class="start {variant}" href={`/practice/video/${activeSetId}`} data-selection-ui onclick={onstart}>
		{label ?? m.excerptResume()}
		{#if variant === 'wide'}<kbd>↵</kbd>{/if}
	</a>
{:else}
	<form
		bind:this={form}
		method="POST"
		action={`/thread/${threadId}?/startVideoPractice`}
		class="start-form"
		data-selection-ui
		onsubmit={onstart}
	>
		<input type="hidden" name="textId" value={textId} />
		<input type="hidden" name="tokenStart" value={excerpt.tokenStart} />
		<input type="hidden" name="tokenEnd" value={excerpt.tokenEnd} />
		<button type="submit" class="start {variant}">
			{label ?? m.excerptPractice()}
			{#if variant === 'wide'}
				<kbd>↵</kbd>
			{:else}
				<span class="minutes">{m.excerptMinutes({ n: EXCERPT_MINUTES })}</span>
			{/if}
		</button>
	</form>
{/if}

<style>
	.start-form {
		display: contents;
	}

	.start {
		display: inline-flex;
		flex: none;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		padding: 6px 12px;
		border: 1px solid var(--main-color);
		border-radius: 4px;
		background: var(--main-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: 0.6875rem;
		line-height: 1.3;
		letter-spacing: 0.06em;
		text-decoration: none;
		text-transform: uppercase;
		white-space: nowrap;
		cursor: pointer;
	}

	.minutes {
		opacity: 0.7;
	}

	.start.outline {
		padding: 5px 11px;
		border-color: color-mix(in srgb, var(--sub-color) 55%, transparent);
		background: none;
		color: var(--main-color);
	}

	.start.outline .minutes {
		opacity: 1;
		color: var(--sub-color);
	}

	.start.strip {
		padding: 8px 16px;
		font-size: 0.75rem;
		letter-spacing: 0.04em;
	}

	.start.wide {
		width: 100%;
		gap: 0.625rem;
		padding: 10px 12px;
		letter-spacing: 0.08em;
	}

	.start.wide kbd {
		padding: 0 5px;
		border: 1px solid color-mix(in srgb, var(--bg-color) 50%, transparent);
		border-radius: 3px;
		font-family: var(--font-mono);
		font-size: 0.59375rem;
	}

	.start:hover {
		background: color-mix(in srgb, var(--main-color) 88%, var(--text-color));
	}

	.start.outline:hover {
		border-color: var(--main-color);
		background: color-mix(in srgb, var(--main-color) 6%, transparent);
	}

	.start:focus-visible {
		outline: 2px solid var(--main-color);
		outline-offset: 2px;
	}
</style>
