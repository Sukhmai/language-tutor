<script lang="ts">
	// Standalone sign-in for a new device: passkey first (discoverable, so
	// the browser offers any passkey incl. the phone-QR hybrid flow), Google
	// second. Bare route -- the root layout renders no app shell for /auth*.

	import { onDestroy } from 'svelte';
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import BrandMark from '$lib/BrandMark.svelte';
	import Button from '$lib/ui/Button.svelte';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';
	import { captureAnalytics } from '$lib/analytics';
	import { googleSignInHref } from '$lib/googleSignInHref';
	import {
		PasskeyRequestError,
		cancelPasskeyCeremony,
		classifyPasskeyError,
		signInWithPasskey
	} from '$lib/passkeyFlow';

	let { data } = $props();

	type AuthState = 'idle' | 'waiting' | 'notfound' | 'failed';
	let state = $state<AuthState>('idle');

	const waiting = $derived(state === 'waiting');
	const googleHref = $derived(googleSignInHref(new URL(data.returnTo, page.url)));

	async function signIn() {
		if (waiting) return;
		state = 'waiting';
		captureAnalytics('save progress method chosen', { method: 'passkey', surface: 'auth_page' });
		try {
			await signInWithPasskey();
		} catch (error) {
			const failure = classifyPasskeyError(error);
			if (failure === 'aborted') return;
			captureAnalytics('passkey prompt failed', { stage: 'login', reason: failure });
			// A prompt the user closed, or an assertion for a credential we don't
			// know, both mean "no usable passkey here"; anything else is a fault.
			const unknownCredential = error instanceof PasskeyRequestError && error.status === 401;
			state = failure === 'dismissed' || unknownCredential ? 'notfound' : 'failed';
			return;
		}
		// Full navigation: the session cookie changed, so reload everything.
		window.location.assign(data.afterSignIn);
	}

	function onGoogleClick(event: MouseEvent) {
		if (waiting) event.preventDefault();
		else captureAnalytics('save progress method chosen', { method: 'google', surface: 'auth_page' });
	}

	onDestroy(() => {
		if (typeof window !== 'undefined') cancelPasskeyCeremony();
	});
</script>

<svelte:head>
	<title>{m.authTitle()} · Amari</title>
	<meta name="robots" content="noindex" />
</svelte:head>

<div class="auth">
	<header>
		<a class="wordmark" href="/"><BrandMark size={20} /><span>Amari</span></a>
		<a class="back" href="/">{m.authBack()}</a>
	</header>

	<main>
		<Eyebrow size="md">{m.authEyebrow()}</Eyebrow>
		<h1>{m.authTitle()}</h1>
		<p class="body">{m.authBody()}</p>

		{#if state === 'notfound'}
			<div class="problem" role="alert">
				<p class="problem-title">{m.passkeyNotFound()}</p>
				<p class="problem-body">{m.passkeyNotFoundBody()}</p>
			</div>
		{:else if state === 'failed'}
			<div class="problem" role="alert">
				<p class="problem-title">{m.passkeySignInFailed()}</p>
			</div>
		{/if}

		<div class="buttons">
			<Button size="touch" full {waiting} onclick={signIn}>
				{#if waiting}
					{m.passkeyWaiting()}
				{:else if state === 'notfound' || state === 'failed'}
					{m.passkeyRetry()}
				{:else}
					{m.passkeySignIn()}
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
		</div>

		{#if waiting}
			<p class="hint">{m.passkeyHybridHint()}</p>
		{/if}

		<div class="new-here">
			<p>{m.authNewHere()}</p>
			<a href="/read">{m.authStartReading()}</a>
		</div>
	</main>

	<footer>amari.study</footer>
</div>

<style>
	.auth {
		display: flex;
		flex-direction: column;
		min-height: 100dvh;
		background: var(--bg-color);
		color: var(--text-color);
	}

	header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding: 2rem 2.5rem;
	}

	.wordmark {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		color: var(--text-color);
		font-family: var(--font-display);
		font-size: var(--text-title-sm);
		text-decoration: none;
	}

	.back {
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		text-decoration: none;
	}

	.back:hover {
		color: var(--text-color);
	}

	main {
		flex: 1;
		display: flex;
		flex-direction: column;
		justify-content: center;
		gap: 1.5rem;
		box-sizing: border-box;
		width: 100%;
		max-width: 24rem;
		margin: 0 auto;
		padding: 0 1rem;
	}

	h1 {
		margin: -0.75rem 0 0;
		font-family: var(--font-display);
		font-weight: 500;
		font-size: var(--text-title-lg);
		line-height: 1.15;
	}

	.body {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body);
		line-height: 1.6;
		text-wrap: pretty;
	}

	.problem {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
	}

	.problem p {
		margin: 0;
	}

	.problem-title {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--error-color);
	}

	.problem-body {
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		line-height: 1.5;
	}

	.buttons {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.back:focus-visible,
	.wordmark:focus-visible,
	.new-here a:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.hint {
		margin: -0.5rem 0 0;
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
		line-height: 1.5;
		color: var(--sub-color);
	}

	.new-here {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
		padding-top: 1rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
		color: var(--sub-color);
	}

	.new-here p {
		margin: 0;
	}

	.new-here a {
		align-self: flex-start;
		color: var(--text-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
	}

	footer {
		padding: 1.5rem;
		text-align: center;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	@media (max-width: 700px) {
		header {
			padding: 14px 1.25rem;
		}

		main {
			flex: 0 1 auto;
			justify-content: flex-start;
			padding: 4.5rem 1.25rem 0;
		}
	}
</style>
