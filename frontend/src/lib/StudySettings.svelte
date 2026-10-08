<script lang="ts">
	import FeedbackMenu from '$lib/FeedbackMenu.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { passkeyChooser } from '$lib/passkeyChooser.svelte';
	import SettingsMenu from '$lib/SettingsMenu.svelte';
	import ThemeSwitcher from '$lib/ThemeSwitcher.svelte';

	let { hasAccount = false }: { hasAccount?: boolean } = $props();
</script>

<!-- position: relative + z-index so the upward-opening menus paint over the
     report region above rather than under it. -->
<div class="footer">
	<ThemeSwitcher variant="panel" />
	<FeedbackMenu />
	<SettingsMenu variant="panel" />
	{#if hasAccount}
		<form method="POST" action="/auth/logout">
			<button type="submit" class="sign-out">{m.signOut()}</button>
		</form>
	{:else}
		<button
			type="button"
			class="sign-in"
			onclick={(event) => passkeyChooser.show('study_panel', event.currentTarget)}
			>{m.acctPromptCta()}</button
		>
	{/if}
</div>

<style>
	.footer {
		position: relative;
		z-index: 1;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0.75rem 1.125rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
	}

	form {
		margin: 0;
	}

	.sign-out,
	.sign-in {
		padding: 0;
		border: none;
		background: none;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		text-decoration: none;
		cursor: pointer;
		transition: color 150ms ease;
	}

	.sign-in {
		color: var(--main-color);
	}

	.sign-out:hover,
	.sign-in:hover {
		color: var(--main-color);
	}
</style>
