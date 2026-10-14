<script lang="ts">
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import SignInMethods from '$lib/SignInMethods.svelte';
	import { getLocale, locales, type Locale } from '$lib/paraglide/runtime.js';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';
	import { languageEndonym } from '$lib/languages';
	import { nativeLanguageChoices, nativeLanguageStore } from '$lib/nativeLanguage.svelte';

	// Language endonyms -- shown in their own language regardless of the
	// current interface language, same convention as native OS language
	// pickers (and consistent with ThemeSwitcher showing theme names
	// untranslated). Picking one stops the interface following "I speak".
	// Where this is rendered. 'panel' is the study panel's settings footer,
	// which sits at the bottom of the viewport and wants quieter chrome: the
	// menu has to open upward or it lands offscreen, and a bordered button
	// would compete with the action strip above it. One prop rather than
	// separate direction/compact flags because there is only one real
	// question here -- which of the two homes is this in.
	let { variant = 'toolbar' }: { variant?: 'toolbar' | 'panel' } = $props();

	let open = $state(false);
	let rootEl: HTMLDivElement | undefined = $state();

	function toggle() {
		open = !open;
	}

	function selectInterfaceLanguage(locale: Locale) {
		nativeLanguageStore.chooseInterface(locale);
	}

	function onWindowClick(event: MouseEvent) {
		if (open && rootEl && !rootEl.contains(event.target as Node)) {
			open = false;
		}
	}

	function onKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') open = false;
	}
</script>

<svelte:window onclick={onWindowClick} onkeydown={onKeydown} />

<div class="settings-menu" class:panel={variant === 'panel'} bind:this={rootEl}>
	<button
		type="button"
		class="trigger"
		aria-haspopup="dialog"
		aria-expanded={open}
		aria-label={m.settingsLabel()}
		onclick={toggle}
	>
		<span class="icon" aria-hidden="true">⚙</span>
		{getLocale()}
	</button>
	{#if open}
		<div class="menu" role="dialog" aria-label={m.settingsLabel()}>
			<div class="group">
				<Eyebrow>{m.iSpeakLabel()}</Eyebrow>
				<div class="chip-row">
					{#each nativeLanguageChoices as code (code)}
						<button
							type="button"
							class="chip"
							class:active={code === nativeLanguageStore.current}
							aria-pressed={code === nativeLanguageStore.current}
							onclick={() => void nativeLanguageStore.set(code)}
						>
							{languageEndonym(code)}
						</button>
					{/each}
				</div>
			</div>
			<div class="group">
				<Eyebrow>{m.interfaceLanguageLabel()}</Eyebrow>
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
			{#if page.data.hasAccount}
				<SignInMethods />
			{/if}
		</div>
	{/if}
</div>

<style>
	.settings-menu {
		position: relative;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.trigger {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		padding: 0.35rem 0.6rem;
		cursor: pointer;
	}

	.icon {
		font-size: var(--text-body-md);
		line-height: 1;
	}

	.menu {
		position: absolute;
		top: calc(100% + 0.35rem);
		right: 0;
		display: flex;
		flex-direction: column;
		gap: 0.85rem;
		width: 16rem;
		padding: 0.75rem;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		box-shadow: var(--elev-popover);
	}

	.group {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
	}

	.chip-row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
	}

	.chip {
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
		letter-spacing: 0;
		text-transform: none;
		color: var(--text-color);
		background: var(--bg-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-pill);
		padding: 0.3rem 0.7rem;
		cursor: pointer;
	}

	.chip:hover {
		border-color: var(--main-color);
	}

	.chip.active {
		background: color-mix(in srgb, var(--main-color) 20%, transparent);
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.panel {
		font-size: var(--text-label-sm);
	}

	.panel .trigger {
		padding: 0.2rem 0.15rem;
		border-color: transparent;
		background: none;
		color: var(--sub-color);
		transition: color 150ms ease;
	}

	.panel .trigger:hover {
		color: var(--main-color);
	}

	/* right: 0 is kept deliberately. The menu is wider than the gap to the
	   panel's right edge, so it overhangs left onto the reading column --
	   ordinary popover behaviour, and what it already does against the
	   viewport in the toolbar. Anchoring left instead would push it off the
	   right edge of the screen, which is the failure that actually breaks it. */
	.panel .menu {
		top: auto;
		bottom: calc(100% + 0.35rem);
	}
</style>
