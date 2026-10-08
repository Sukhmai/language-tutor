<script lang="ts">
	// "Save progress" chooser: passkey first, Google second. Desktop gets a
	// centered dialog over a scrim; mobile gets the shared bottom sheet. Both
	// render the same body, so copy and states can't drift. Opened through
	// passkeyChooser.show() from every sign-in entry point; mounted once in
	// the root layout.

	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import BrandMark from '$lib/BrandMark.svelte';
	import Button from '$lib/ui/Button.svelte';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';
	import SheetShell from '$lib/SheetShell.svelte';
	import { focusTrap } from '$lib/focusTrap';
	import { googleSignInHref } from '$lib/googleSignInHref';
	import { mobile } from '$lib/mobile.svelte';
	import { passkeyChooser } from '$lib/passkeyChooser.svelte';

	const waiting = $derived(passkeyChooser.state === 'waiting');
	const unsupported = $derived(passkeyChooser.state === 'unsupported');
	const failed = $derived(passkeyChooser.state === 'error');
	const googleHref = $derived(googleSignInHref(page.url));
	const authHref = $derived(`/auth?returnTo=${encodeURIComponent(page.url.pathname + page.url.search)}`);

	function onGoogleClick(event: MouseEvent) {
		if (waiting) {
			event.preventDefault();
			return;
		}
		passkeyChooser.chooseGoogle();
	}

	// Sheet: drag the grip down to dismiss.
	let dragStartY: number | null = null;
	function onGripPointerdown(event: PointerEvent) {
		dragStartY = event.clientY;
		(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
	}
	function onGripPointerup(event: PointerEvent) {
		if (dragStartY !== null && event.clientY - dragStartY > 60) passkeyChooser.close();
		dragStartY = null;
	}
	function onGripKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' || event.key === 'Enter' || event.key === ' ') passkeyChooser.close();
	}
</script>

{#snippet header()}
	<div class="head">
		<Eyebrow size="md" tone="main">
			<BrandMark size={16} glyph="var(--sub-alt-color)" />
			<span>{m.authChooserEyebrow()}</span>
		</Eyebrow>
		<button type="button" class="close" aria-label={m.authChooserClose()} onclick={() => passkeyChooser.close()}
			>×</button
		>
	</div>
{/snippet}

{#snippet body()}
	<div class="copy">
		<h2 id="save-progress-title">{m.authChooserTitle()}</h2>
		<p>{m.authChooserBody()}</p>
	</div>

	{#if failed}
		<p class="error" role="alert">{m.passkeyCreateFailed()}</p>
	{/if}

	<div class="buttons">
		{#if unsupported}
			<Button size="touch" full href={googleHref} onclick={onGoogleClick}>
				{m.continueWithGoogle()}
			</Button>
			<div class="placeholder">{m.passkeyUnavailable()}</div>
		{:else}
			<Button size="touch" full {waiting} onclick={() => !waiting && passkeyChooser.create()}>
				{#if waiting}
					{m.passkeyWaiting()}
				{:else if failed}
					{m.passkeyRetry()}
				{:else}
					{m.passkeyCreate()}
				{/if}
			</Button>
			<Button
				variant="secondary"
				size="touch"
				full
				disabled={waiting}
				href={googleHref}
				onclick={onGoogleClick}
			>
				{m.continueWithGoogle()}
			</Button>
		{/if}
	</div>

	<p class="foot">
		<span class="have">{m.authChooserHaveAccount()}</span>
		<a href={authHref}>{m.authChooserSignIn()}</a>
	</p>
{/snippet}

{#if passkeyChooser.open}
	{#if mobile.active}
		<SheetShell
			motion="modal"
			open
			scrimVisible
			scrimZIndex={60}
			zIndex={61}
			role="dialog"
			modal
			label={m.authChooserTitle()}
			onScrimClick={() => passkeyChooser.close()}
			gripInteractive
			gripLabel={m.authChooserClose()}
			{onGripPointerdown}
			{onGripPointerup}
			{onGripKeydown}
			{header}
		>
			<div class="sheet-body" use:focusTrap={{ onEscape: () => passkeyChooser.close() }} tabindex="-1">
				{@render body()}
			</div>
		</SheetShell>
	{:else}
		<div class="scrim" role="presentation" onclick={() => passkeyChooser.close()}></div>
		<div
			class="dialog"
			role="dialog"
			aria-modal="true"
			aria-labelledby="save-progress-title"
			tabindex="-1"
			use:focusTrap={{ onEscape: () => passkeyChooser.close() }}
		>
			<div class="dialog-body">
				{@render header()}
				{@render body()}
			</div>
		</div>
	{/if}
{/if}

<style>
	.scrim {
		position: fixed;
		inset: 0;
		z-index: 60;
		background: color-mix(in srgb, var(--bg-color) 55%, transparent);
	}

	.dialog {
		position: fixed;
		top: 50%;
		left: 50%;
		z-index: 61;
		width: min(26rem, calc(100vw - 2rem));
		transform: translate(-50%, -50%);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		box-shadow: var(--elev-dialog);
	}

	.dialog:focus {
		outline: none;
	}

	.dialog-body {
		display: flex;
		flex-direction: column;
		gap: 1.15rem;
		padding: 1.25rem 1.5rem;
	}

	.sheet-body {
		display: flex;
		flex-direction: column;
		gap: 1.15rem;
		padding: 0 16px 1.5rem;
	}

	.sheet-body:focus {
		outline: none;
	}

	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}

	.close {
		border: none;
		background: none;
		color: var(--sub-color);
		font-size: 1.4em;
		line-height: 1;
		cursor: pointer;
	}

	.close:hover {
		color: var(--text-color);
	}

	.copy h2 {
		margin: 0;
		font-family: var(--font-display);
		font-weight: 500;
		font-size: var(--text-title-md);
		line-height: 1.2;
		color: var(--text-color);
	}

	.copy p {
		margin: 0.5rem 0 0;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		line-height: 1.5;
		color: var(--text-color);
		text-wrap: pretty;
	}

	.error {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--error-color);
	}

	.buttons {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.placeholder {
		display: flex;
		align-items: center;
		justify-content: center;
		box-sizing: border-box;
		min-height: var(--control-h-touch);
		padding: 0 1rem;
		border: 1px dashed var(--sub-color);
		border-radius: var(--radius-sm);
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-control);
		text-align: center;
	}

	.close:focus-visible,
	.foot a:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.foot {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.75rem;
		margin: 0;
		padding-top: 0.85rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
	}

	.have {
		color: var(--sub-color);
	}

	.foot a {
		color: var(--text-color);
		text-decoration: underline;
		text-underline-offset: 3px;
	}

	/* The sheet header carries its own padding; the dialog's comes from the body. */
	:global(.sheet) .head {
		padding: 6px 16px 12px;
	}

	:global(.sheet) .close {
		width: 32px;
		height: 32px;
	}
</style>
