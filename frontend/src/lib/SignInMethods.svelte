<script lang="ts">
	// Settings > Sign-in methods. Only rendered for signed-in users. One list
	// for both homes: the desktop settings popover and the mobile sheet
	// (variant="sheet" gets the larger touch targets).

	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { captureAnalytics } from '$lib/analytics';
	import { googleSignInHref } from '$lib/googleSignInHref';
	import { classifyPasskeyError, createPasskey, passkeysSupported } from '$lib/passkeyFlow';
	import { canRemove, needsSecondPasskey, type SignInMethodsState } from '$lib/signInMethods';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';

	let { variant = 'menu' }: { variant?: 'menu' | 'sheet' } = $props();

	let methods = $state<SignInMethodsState | null>(null);
	let canAdd = $state(false);
	let busy = $state(false);
	let failed = $state(false);

	const dateFormat = $derived(new Intl.DateTimeFormat(getLocale(), { month: 'short', day: 'numeric' }));

	async function load() {
		try {
			const res = await fetch('/api/passkey/methods');
			if (res.ok) methods = await res.json();
		} catch {
			// Leave the list empty; the rest of settings still works.
		}
	}

	onMount(() => {
		void load();
		void passkeysSupported().then((ok) => (canAdd = ok));
	});

	async function mutate(request: () => Promise<Response | void>, change: string) {
		if (busy) return;
		busy = true;
		failed = false;
		try {
			const res = await request();
			if (res && !res.ok) throw new Error(String(res.status));
			captureAnalytics('sign in methods changed', { change });
			await load();
		} catch (error) {
			if (classifyPasskeyError(error) !== 'dismissed') failed = true;
		} finally {
			busy = false;
		}
	}

	const addPasskey = () => mutate(() => createPasskey().then(() => undefined), 'passkey added');
	const removePasskey = (id: string) =>
		mutate(() => fetch(`/api/passkey/${encodeURIComponent(id)}`, { method: 'DELETE' }), 'passkey removed');
	const removeGoogle = () => mutate(() => fetch('/api/passkey/google', { method: 'DELETE' }), 'google removed');
</script>

{#if methods}
	<div class="group" class:sheet={variant === 'sheet'}>
		<Eyebrow>{m.signInMethods()}</Eyebrow>

		<ul>
			{#each methods.passkeys as passkey (passkey.id)}
				<li>
					<div class="info">
						<span class="name">{passkey.name}</span>
						<span class="meta">{m.methodAdded({ date: dateFormat.format(new Date(passkey.createdAt)) })}</span>
					</div>
					{#if canRemove(methods)}
						<button type="button" class="action" disabled={busy} onclick={() => removePasskey(passkey.id)}
							>{m.methodRemove()}</button
						>
					{/if}
				</li>
			{/each}

			<li>
				<div class="info">
					<span class="name">{m.methodGoogle()}</span>
					<span class="meta"
						>{methods.googleLinked ? m.methodGoogleConnected() : m.methodGoogleNotConnected()}</span
					>
				</div>
				{#if methods.googleLinked}
					{#if canRemove(methods)}
						<button type="button" class="action" disabled={busy} onclick={removeGoogle}
							>{m.methodRemove()}</button
						>
					{/if}
				{:else}
					<a class="action" href={googleSignInHref(page.url)}>{m.methodConnect()}</a>
				{/if}
			</li>
		</ul>

		{#if canAdd}
			<button type="button" class="add" disabled={busy} onclick={addPasskey}>
				{variant === 'sheet' ? m.addPasskey() : `+ ${m.addPasskey()}`}
			</button>
		{/if}

		{#if needsSecondPasskey(methods)}
			<p class="hint">{m.methodSecondPasskeyHint()}</p>
		{/if}
		{#if failed}
			<p class="error" role="alert">{m.methodUpdateFailed()}</p>
		{/if}
	</div>
{/if}

<style>
	.group {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
		padding-top: 0.75rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
		text-transform: none;
	}

	ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}

	li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		padding: 0.5rem 0;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 25%, transparent);
	}

	.info {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		min-width: 0;
	}

	.name {
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
		letter-spacing: 0;
		color: var(--text-color);
	}

	.meta {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.action,
	.add {
		padding: 0;
		border: none;
		background: none;
		color: var(--main-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		text-decoration: none;
		cursor: pointer;
	}

	.add {
		align-self: flex-start;
		color: var(--sub-color);
	}

	.add:hover,
	.action:hover {
		color: var(--text-color);
	}

	.action:disabled,
	.add:disabled {
		opacity: 0.5;
		cursor: default;
	}

	.action:focus-visible,
	.add:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.hint,
	.error {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
		line-height: 1.4;
		letter-spacing: 0;
		color: var(--sub-color);
	}

	.error {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--error-color);
	}

	.sheet li {
		min-height: 56px;
		padding: 0;
	}

	.sheet .name {
		font-size: var(--text-body);
	}

	.sheet .meta {
		font-size: var(--text-label-sm);
	}

	.sheet .action {
		display: inline-flex;
		align-items: center;
		justify-content: flex-end;
		min-width: 44px;
		min-height: 44px;
		font-size: var(--text-label-md);
	}

	.sheet .add {
		align-self: stretch;
		min-height: 44px;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		color: var(--text-color);
		font-size: var(--text-label-md);
	}
</style>
