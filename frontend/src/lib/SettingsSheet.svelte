<script lang="ts">
	// The mobile settings sheet: theme, the three language pickers, sign in/out.
	// Modal (scrim blocks, focus trapped, page behind inert, body scroll locked)
	// and two-state -- no detents, no drag. The sheet *chrome* is SheetShell,
	// shared with BottomSheet so the two can't visually diverge; everything
	// modal-specific lives here.

	import { captureAnalytics } from '$lib/analytics';
	import { languageDisplayName } from '$lib/languages';
	import {
		inputLanguages,
		inputLanguageStore,
		targetLanguages,
		targetLanguageStore
	} from '$lib/languageSettings.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale, locales, setLocale, type Locale } from '$lib/paraglide/runtime.js';
	import { themeStore } from '$lib/theme.svelte';
	import { themes, type ThemeName } from '$lib/themes';
	import SheetShell from '$lib/SheetShell.svelte';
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

	const localeNames: Record<Locale, string> = {
		en: 'English',
		es: 'Español'
	};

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

	function recordChange(
		setting: 'theme' | 'interface_language' | 'text_language' | 'translation_language',
		value: string
	) {
		captureAnalytics('setting changed', {
			language: inputLanguageStore.current,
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
		setLocale(locale);
	}

	function selectInputLanguage(language: (typeof inputLanguages)[number]) {
		if (language === inputLanguageStore.current) return;
		inputLanguageStore.set(language);
		recordChange('text_language', language);
	}

	function selectTargetLanguage(language: (typeof targetLanguages)[number]) {
		if (language === targetLanguageStore.current) return;
		targetLanguageStore.set(language);
		recordChange('translation_language', language);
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
				{#each Object.entries(themes) as [name, theme] (name)}
					<button
						type="button"
						class="theme-option"
						class:active={name === themeStore.current}
						aria-pressed={name === themeStore.current}
						onclick={() => selectTheme(name as ThemeName)}
					>
						<span class="swatch" style={`background: ${theme.main}`}></span>
						{name}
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
						{localeNames[locale]}
					</button>
				{/each}
			</div>
		</div>

		<div class="group">
			<p class="group-label">{m.inputLanguageLabel()}</p>
			<div class="chip-row">
				{#each inputLanguages as language (language)}
					<button
						type="button"
						class="chip"
						class:active={language === inputLanguageStore.current}
						aria-pressed={language === inputLanguageStore.current}
						onclick={() => selectInputLanguage(language)}
					>
						{languageDisplayName(language, getLocale())}
					</button>
				{/each}
			</div>
		</div>

		<div class="group">
			<p class="group-label">{m.targetLanguageLabel()}</p>
			<div class="chip-row">
				{#each targetLanguages as language (language)}
					<button
						type="button"
						class="chip"
						class:active={language === targetLanguageStore.current}
						aria-pressed={language === targetLanguageStore.current}
						onclick={() => selectTargetLanguage(language)}
					>
						{languageDisplayName(language, getLocale())}
					</button>
				{/each}
			</div>
		</div>
	</div>

	<footer>
		{#if hasAccount}
			<form method="POST" action="/auth/logout">
				<button type="submit" class="sign-out">{m.signOut()}</button>
			</form>
		{:else}
			<a href="/auth/google" class="sign-in">{m.signInWithGoogle()}</a>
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
		font-size: 0.65rem;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.title-row p {
		letter-spacing: 0.12em;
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
		font-size: 16px;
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
		padding: 0 16px 4px;
		overflow-y: auto;
	}

	.group {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.group-label {
		letter-spacing: 0.04em;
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
		border-radius: 4px;
		background: var(--bg-color);
		color: var(--text-color);
		font: 0.7rem var(--font-mono);
		letter-spacing: 0.04em;
		text-transform: uppercase;
		cursor: pointer;
	}

	.swatch {
		flex: 0 0 auto;
		width: 0.75rem;
		height: 0.75rem;
		border-radius: 50%;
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
		border-radius: 999px;
		background: var(--bg-color);
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: 15px;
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
		outline: 2px solid var(--main-color);
		outline-offset: 2px;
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
		font-size: 0.625rem;
		letter-spacing: 0.04em;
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
