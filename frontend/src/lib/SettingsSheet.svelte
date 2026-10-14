<script lang="ts">
	// The mobile settings sheet: theme, interface language, sign in/out.
	// Modal (scrim blocks, focus trapped, page behind inert, body scroll locked)
	// and two-state -- no detents, no drag. The sheet *chrome* is SheetShell,
	// shared with BottomSheet so the two can't visually diverge; everything
	// modal-specific lives here.

	import { page } from '$app/state';
	import { captureAnalytics } from '$lib/analytics';
	import { studyLanguage } from '$lib/studyLanguage';
	import { passkeyChooser } from '$lib/passkeyChooser.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import Button from '$lib/ui/Button.svelte';
	import { getLocale, locales, type Locale } from '$lib/paraglide/runtime.js';
	import { languageEndonym } from '$lib/languages';
	import { nativeLanguageChoices, nativeLanguageStore } from '$lib/nativeLanguage.svelte';
	import { themeStore } from '$lib/theme.svelte';
	import { themeNames, type ThemeName } from '$lib/themes';
	import SheetShell from '$lib/SheetShell.svelte';
	import SignInMethods from '$lib/SignInMethods.svelte';
	import { tick } from 'svelte';

	let {
		open,
		hasAccount = false,
		onClose
	}: {
		open: boolean;
		hasAccount?: boolean;
		onClose: () => void;
	} = $props();

	let sheetEl: HTMLElement | undefined = $state();
	let closeButtonEl: HTMLButtonElement | undefined = $state();

	$effect(() => {
		if (!open) return;

		const previousOverflow = document.body.style.overflow;
		document.body.style.overflow = 'hidden';
		void tick().then(() => closeButtonEl?.focus());

		return () => {
			document.body.style.overflow = previousOverflow;
		};
	});

	function recordChange(setting: 'theme' | 'interface_language' | 'native_language', value: string) {
		captureAnalytics('setting changed', {
			language: studyLanguage(),
			source: 'mobile_sheet',
			setting,
			value
		});
	}

	function selectTheme(name: ThemeName) {
		if (name === themeStore.current) return;
		themeStore.set(name);
		recordChange('theme', name);
	}

	function selectInterfaceLanguage(locale: Locale) {
		if (locale === getLocale()) return;
		recordChange('interface_language', locale);
		nativeLanguageStore.chooseInterface(locale);
	}

	function selectNative(code: string) {
		if (code === nativeLanguageStore.current) return;
		recordChange('native_language', code);
		void nativeLanguageStore.set(code);
	}

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && open) onClose();
	}

	function trapFocus(event: KeyboardEvent) {
		if (event.key !== 'Tab' || !sheetEl) return;

		const focusable = Array.from(
			sheetEl.querySelectorAll<HTMLElement>(
				'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'
			)
		);
		if (focusable.length === 0) return;

		const first = focusable[0];
		const last = focusable[focusable.length - 1];
		if (event.shiftKey && document.activeElement === first) {
			event.preventDefault();
			last.focus();
		} else if (!event.shiftKey && document.activeElement === last) {
			event.preventDefault();
			first.focus();
		}
	}
</script>

<svelte:window onkeydown={onWindowKeydown} />

<SheetShell
	bind:sheetEl
	id="mobile-settings-sheet"
	label={m.settingsLabel()}
	role="dialog"
	modal
	motion="modal"
	{open}
	scrimVisible={open}
	onScrimClick={onClose}
	ariaHidden={!open}
	inert={!open}
	zIndex={22}
	onSheetKeydown={trapFocus}
>
	{#snippet header()}
		<div class="title-row">
			<p>{m.settingsLabel()}</p>
			<button
				bind:this={closeButtonEl}
				type="button"
				class="close"
				aria-label={m.settingsCloseLabel()}
				onclick={onClose}
			>×</button>
		</div>
	{/snippet}

	<div class="body">
		<div class="group">
			<p class="group-label">{m.themeLabel()}</p>
			<div class="theme-grid">
				{#each themeNames as name (name)}
					<button
						type="button"
						class="theme-option"
						class:active={name === themeStore.current}
						aria-pressed={name === themeStore.current}
						onclick={() => selectTheme(name)}
					>
						<span class="swatch" data-theme={name}></span>
						{name}
					</button>
				{/each}
			</div>
		</div>

		<div class="group">
			<p class="group-label">{m.iSpeakLabel()}</p>
			<div class="chip-row">
				{#each nativeLanguageChoices as code (code)}
					<button
						type="button"
						class="chip"
						class:active={code === nativeLanguageStore.current}
						aria-pressed={code === nativeLanguageStore.current}
						onclick={() => selectNative(code)}
					>
						{languageEndonym(code)}
					</button>
				{/each}
			</div>
		</div>

		<div class="group">
			<p class="group-label">{m.interfaceLanguageLabel()}</p>
			<div class="chip-row">
				{#each locales as locale (locale)}
					<button
						type="button"
						class="chip"
						class:active={locale === getLocale()}
						aria-pressed={locale === getLocale()}
						onclick={() => selectInterfaceLanguage(locale)}
					>
						{languageEndonym(locale)}
					</button>
				{/each}
			</div>
		</div>

		{#if open && hasAccount}
			<SignInMethods variant="sheet" />
		{/if}

		{#if open}
			<div class="group feedback-group">
				<Button
					variant="secondary"
					full
					href="https://www.reddit.com/r/amaristudy/submit?title=Feedback%3A&selftext=true&text=Feedback+on+Amari%3A%0A%0A"
					target="_blank"
					rel="noopener noreferrer"
					onclick={() =>
						captureAnalytics('feedback link clicked', {
							language: studyLanguage(),
							source: 'mobile_sheet'
						})}
				>{m.feedbackLabel()}</Button>
			</div>
		{/if}

	</div>

	<footer>
		{#if hasAccount}
			<form method="POST" action="/auth/logout">
				<button type="submit" class="sign-out">{m.signOut()}</button>
			</form>
		{:else}
			<button
				type="button"
				class="sign-in"
				onclick={() => {
					onClose();
					void passkeyChooser.show('settings_sheet');
				}}>{m.acctPromptCta()}</button
			>
		{/if}
	</footer>
</SheetShell>

<style>
	.title-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding: 6px 16px 12px;
	}

	.title-row p,
	.group-label {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		text-transform: uppercase;
		letter-spacing: var(--tracking-label);
		color: var(--sub-color);
	}

	.close {
		position: relative;
		display: grid;
		place-items: center;
		width: 32px;
		height: 32px;
		margin: -6px -8px -6px 0;
		padding: 0;
		border: none;
		background: none;
		color: var(--sub-color);
		font-size: var(--text-body);
		line-height: 1;
		cursor: pointer;
	}

	.close::after {
		position: absolute;
		inset: -6px;
		content: '';
	}

	.body {
		flex: 1 1 auto;
		min-height: 0;
		display: flex;
		flex-direction: column;
		gap: 1.15rem;
		padding: 0 16px 1.5rem;
		overflow-y: auto;
	}

	.group {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.feedback-group {
		padding-top: 1rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.theme-grid {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.5rem;
	}

	.theme-option {
		display: flex;
		align-items: center;
		gap: 0.55rem;
		min-height: 44px;
		padding: 0 0.7rem;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		color: var(--text-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		cursor: pointer;
	}

	.swatch {
		flex: 0 0 auto;
		width: 0.75rem;
		height: 0.75rem;
		border-radius: 50%;
		background: var(--main-color);
	}

	.chip-row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}

	.chip {
		min-height: 44px;
		padding: 0 1.1rem;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-pill);
		background: var(--bg-color);
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: var(--text-body);
		cursor: pointer;
	}

	.theme-option.active,
	.chip.active {
		border-color: var(--main-color);
		background: color-mix(in srgb, var(--main-color) 20%, transparent);
		color: var(--main-color);
	}

	.theme-option:hover,
	.chip:hover {
		border-color: var(--main-color);
	}

	.close:focus-visible,
	.theme-option:focus-visible,
	.chip:focus-visible,
	.sign-out:focus-visible,
	.sign-in:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	footer {
		flex: 0 0 auto;
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: 0.5rem;
		padding: 0.85rem 1.125rem calc(0.85rem + env(safe-area-inset-bottom, 0));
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

	.sign-in,
	.sign-out:hover,
	.sign-in:hover {
		color: var(--main-color);
	}

	@media (prefers-reduced-motion: reduce) {
		.sign-out,
		.sign-in {
			transition: none;
		}
	}
</style>
