<script lang="ts">
	// The "save your progress" nudge (opens the passkey / Google chooser).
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
	import Button from '$lib/ui/Button.svelte';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';
	import { acctPrompt } from '$lib/acctPrompt.svelte';
	import { passkeyChooser } from '$lib/passkeyChooser.svelte';
	import { captureAnalytics } from '$lib/analytics';
	import { sheetPresence } from '$lib/sheetPresence.svelte';

	const isReturning = $derived(acctPrompt.reason === 'returning');
	const title = $derived(isReturning ? m.acctPromptTitleReturning() : m.acctPromptTitle());
	const body = $derived(m.acctPromptBody());

	// Both surfaces share the strip above the nav with the bottom sheets, so
	// they step aside while one is open (the card returns when it closes).
	const showCard = $derived(acctPrompt.visible && !sheetPresence.occupied);

	const showPill = $derived(
		!acctPrompt.visible &&
			!sheetPresence.occupied &&
			acctPrompt.pillTick >= 0 &&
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

	function accept(surface: 'card' | 'pill', trigger: HTMLElement) {
		captureAnalytics('account prompt accepted', { reason: acctPrompt.reason, surface });
		acctPrompt.accept();
		void passkeyChooser.show(`prompt_${surface}`, trigger);
	}

	function dismiss() {
		captureAnalytics('account prompt dismissed', { reason: acctPrompt.reason });
		acctPrompt.dismiss();
	}

	function dismissPill() {
		captureAnalytics('account prompt dismissed', { reason: acctPrompt.reason, surface: 'pill' });
		acctPrompt.dismissPill();
	}

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && showCard) dismiss();
	}
</script>

<svelte:window onkeydown={onWindowKeydown} />

{#if showCard}
	<div class="card" role="dialog" aria-modal="false" aria-labelledby="acct-prompt-title">
		<Eyebrow id="acct-prompt-title" size="md" tone="main">
			<BrandMark size={16} glyph="var(--sub-alt-color)" />
			<span>{title}</span>
		</Eyebrow>
		<p class="body">{body}</p>
		<div class="actions">
			<Button onclick={(e: MouseEvent) => accept('card', e.currentTarget as HTMLElement)}>
				{m.acctPromptCta()}
			</Button>
			<Button variant="ghost" onclick={dismiss}>{m.acctPromptDismiss()}</Button>
		</div>
	</div>
{:else if showPill}
	<div class="pill">
		<button type="button" class="pill-link" onclick={(e) => accept('pill', e.currentTarget)}>
			{m.acctPromptSavePill()}
		</button>
		<button
			type="button"
			class="pill-close"
			aria-label={m.acctPromptPillDismiss()}
			onclick={dismissPill}>×</button
		>
	</div>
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
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		background: var(--sub-alt-color);
		box-shadow: var(--elev-popover);
		animation: acct-prompt-in 200ms var(--ease-sheet);
	}

	.body {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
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

	.pill-link:focus-visible,
	.pill-close:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.pill {
		display: flex;
		align-items: center;
		position: fixed;
		right: 1.25rem;
		bottom: 1.25rem;
		z-index: 45;
		padding: 0.4rem 0.4rem 0.4rem 0.85rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 60%, transparent);
		border-radius: var(--radius-pill);
		background: var(--sub-alt-color);
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		box-shadow: var(--elev-popover);
	}

	.pill-link {
		padding: 0;
		border: none;
		background: none;
		color: inherit;
		font: inherit;
		letter-spacing: inherit;
		cursor: pointer;
	}

	.pill-close {
		margin-left: 0.35rem;
		padding: 0 0.4rem;
		border: none;
		background: none;
		color: inherit;
		font-size: 1.4em;
		line-height: 1;
		cursor: pointer;
	}

	.pill:hover,
	.pill:focus-within {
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
