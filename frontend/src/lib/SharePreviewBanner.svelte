<script lang="ts">
	// Top-of-reader marker for a shared lesson the visitor hasn't added yet.
	// Adding imports the lesson (creating a guest first if there is no
	// session) and lands them on their own copy.
	import { enhance } from '$app/forms';
	import { m } from '$lib/paraglide/messages.js';
	import type { ReaderForm } from '$lib/readerData';
	import Button from '$lib/ui/Button.svelte';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';

	let { shareId, form }: { shareId: string; form?: ReaderForm } = $props();
	let adding = $state(false);
</script>

<aside class="banner" aria-label={m.sharePreviewTag()}>
	<div class="copy">
		<Eyebrow tone="main">{m.sharePreviewTag()}</Eyebrow>
		<p>{m.sharePreviewBody()}</p>
		{#if form && 'sharePreviewError' in form && form.sharePreviewError}<p class="error" role="alert">{form.sharePreviewError}</p>{/if}
	</div>
	<form
		method="POST"
		action={`/share/${shareId}?/study`}
		use:enhance={() => {
			adding = true;
			return async ({ update }) => {
				await update();
				adding = false;
			};
		}}
	>
		<Button type="submit" waiting={adding}>{adding ? m.shareAdding() : m.sharePreviewAdd()}</Button>
	</form>
</aside>

<style>
	.banner {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 12px 16px;
		margin: 0 0 1.4rem;
		padding: 0.75rem 1rem;
		border: 1px solid var(--sub-alt-color);
		border-left: 2px solid var(--main-color);
		border-radius: var(--radius-sm);
		background: var(--sub-alt-color);
	}

	.copy {
		display: flex;
		flex: 1 1 18rem;
		flex-direction: column;
		gap: 0.3rem;
	}

	p {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		line-height: var(--leading-body);
		color: var(--text-color);
	}

	.error {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--error-color);
	}

	form {
		margin: 0;
	}
</style>
