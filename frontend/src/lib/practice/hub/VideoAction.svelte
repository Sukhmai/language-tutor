<script lang="ts">
	import type { Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import Button from '$lib/ui/Button.svelte';
	import { actionExcerpt, recapSetId, type LibraryVideo } from '$lib/practice/library';

	// A video's primary action: resume its unfinished excerpt in the runner,
	// start the next one (the thread page's startVideoPractice action, same as
	// ExcerptStart), or open the latest recap once every excerpt is done.
	// activate() lets a whole card act as the control. `asButton` renders the
	// shared Button; otherwise `class` styles a bare link/button (VideoCard's CTA).
	let {
		video,
		class: className = '',
		asButton = false,
		children
	}: { video: LibraryVideo; class?: string; asButton?: boolean; children: Snippet } = $props();

	const excerpt = $derived(actionExcerpt(video));
	const href = $derived.by(() => {
		if (excerpt?.state === 'active') return `/practice/video/${excerpt.setId}`;
		if (excerpt) return undefined;
		const setId = recapSetId(video);
		return setId ? `/practice/video/${setId}/recap` : undefined;
	});

	let form: HTMLFormElement | undefined = $state();
	export function activate() {
		if (href) goto(href);
		else form?.requestSubmit();
	}
</script>

{#if href}
	{#if asButton}
		<Button {href}>{@render children()}</Button>
	{:else}
		<a class={className} {href}>{@render children()}</a>
	{/if}
{:else if excerpt}
	<form
		bind:this={form}
		method="POST"
		action={`/thread/${video.threadId}?/startVideoPractice`}
		class="start-form"
	>
		<input type="hidden" name="textId" value={video.textId} />
		<input type="hidden" name="tokenStart" value={excerpt.tokenStart} />
		<input type="hidden" name="tokenEnd" value={excerpt.tokenEnd} />
		{#if asButton}
			<Button type="submit">{@render children()}</Button>
		{:else}
			<button type="submit" class={className}>{@render children()}</button>
		{/if}
	</form>
{/if}

<style>
	.start-form {
		display: contents;
	}
</style>
