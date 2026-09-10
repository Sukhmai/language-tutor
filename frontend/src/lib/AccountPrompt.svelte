<script lang="ts">
	// The "sign in with Google to save your progress" nudge.
	//
	// Mounted once in the root layout; the layout (and the practice / probe
	// recap screens) decide *when* it appears via acctPrompt.maybeShow(). This
	// component is just the surface: a dismissible card, bottom-right on
	// desktop and pinned above the nav on mobile -- non-blocking, no scrim, no
	// focus trap. Once it has been dismissed at least once, a quiet "Save
	// progress" pill stays available in its place.

	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import BrandMark from '$lib/BrandMark.svelte';
	import { acctPrompt } from '$lib/acctPrompt.svelte';
	import { googleSignInHref } from '$lib/googleSignInHref';
	import { captureAnalytics } from '$lib/analytics';

	const signInHref = $derived(googleSignInHref(page.url));

	const isReturning = $derived(acctPrompt.reason === 'returning');
	const title = $derived(isReturning ? m.acctPromptTitleReturning() : m.acctPromptTitle());
	const body = $derived(isReturning ? m.acctPromptBodyReturning() : m.acctPromptBody());

	const showPill = $derived(
		!acctPrompt.visible &&
			acctPrompt.passiveVisible({
				hasAccount: page.data.hasAccount,
				pathname: page.url.pathname
			})
	);

	let loggedReason: string | undefined;
	$effect(() => {
		if (acctPrompt.visible && loggedReason !== acctPrompt.reason) {
			loggedReason = acctPrompt.reason;
			captureAnalytics('account prompt shown', { reason: acctPrompt.reason });
		}
		if (!acctPrompt.visible) loggedReason = undefined;
	});

	function accept(surface: 'card' | 'pill') {
		captureAnalytics('account prompt accepted', { reason: acctPrompt.reason, surface });
		acctPrompt.accept();
		// The <a> navigation proceeds on its own.
	}

	function dismiss() {
		captureAnalytics('account prompt dismissed', { reason: acctPrompt.reason });
		acctPrompt.dismiss();
	}

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && acctPrompt.visible) dismiss();
	}
</script>

<svelte:window onkeydown={onWindowKeydown} />

{#if acctPrompt.visible}
	<div class="card" role="dialog" aria-modal="false" aria-labelledby="acct-prompt-title">
		<p id="acct-prompt-title" class="title">
			<BrandMark size={16} glyph="var(--sub-alt-color)" />
			<span>{title}</span>
		</p>
		<p class="body">{body}</p>
		<div class="actions">
			<a class="cta" href={signInHref} onclick={() => accept('card')}>{m.signInWithGoogle()}</a>
			<button type="button" class="ghost" onclick={dismiss}>{m.acctPromptDismiss()}</button>
		</div>
	</div>
{:else if showPill}
	<a class="pill" href={signInHref} onclick={() => accept('pill')}>{m.acctPromptSavePill()}</a>
{/if}

<style>
	.card {
		position: fixed;
		right: 1.25rem;
		bottom: 1.25rem;
		z-index: 45;
		display: flex;
		flex-direction: column;
		gap: 0.6rem;
		width: min(21rem, calc(100vw - 2.5rem));
		padding: 1.1rem 1.15rem 1rem;
		border: 1px solid var(--main-color);
		border-radius: 0.5rem;
		background: var(--sub-alt-color);
		box-shadow: 0 12px 34px rgba(0, 0, 0, 0.18);
		animation: acct-prompt-in 200ms cubic-bezier(0.32, 0.72, 0, 1);
	}

	.title {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--main-color);
	}

	.body {
		margin: 0;
		font-family: var(--font-body);
		font-size: 0.85rem;
		line-height: 1.5;
		color: var(--text-color);
		text-wrap: pretty;
	}

	.actions {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin-top: 0.15rem;
	}

	.cta {
		flex: 0 0 auto;
		padding: 0.45rem 1rem;
		border: 1px solid var(--main-color);
		border-radius: 4px;
		background: var(--main-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.03em;
		text-decoration: none;
	}

	.ghost {
		flex: 0 0 auto;
		padding: 0.45rem 0.5rem;
		border: none;
		background: none;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.7rem;
		cursor: pointer;
	}

	.cta:hover {
		background: color-mix(in srgb, var(--main-color) 85%, var(--bg-color));
	}

	.ghost:hover {
		color: var(--text-color);
	}

	.cta:focus-visible,
	.ghost:focus-visible,
	.pill:focus-visible {
		outline: 2px solid var(--main-color);
		outline-offset: 2px;
	}

	.pill {
		position: fixed;
		right: 1.25rem;
		bottom: 1.25rem;
		z-index: 45;
		padding: 0.4rem 0.85rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 60%, transparent);
		border-radius: 999px;
		background: var(--sub-alt-color);
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.04em;
		text-decoration: none;
		box-shadow: 0 4px 14px rgba(0, 0, 0, 0.12);
	}

	.pill:hover {
		color: var(--main-color);
		border-color: var(--main-color);
	}

	@keyframes acct-prompt-in {
		from {
			opacity: 0;
			transform: translateY(0.75rem);
		}
	}

	@media (max-width: 700px) {
		.card {
			right: 0.75rem;
			left: 0.75rem;
			bottom: calc(var(--app-nav-mobile-height) + 0.75rem + env(safe-area-inset-bottom, 0));
			width: auto;
		}

		.pill {
			right: 0.75rem;
			bottom: calc(var(--app-nav-mobile-height) + 0.75rem + env(safe-area-inset-bottom, 0));
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.card {
			animation: none;
		}
	}
</style>
