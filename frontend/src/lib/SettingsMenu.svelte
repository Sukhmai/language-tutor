<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale, locales, setLocale, type Locale } from '$lib/paraglide/runtime.js';
	import { languageDisplayName } from '$lib/languages';
	import {
		inputLanguages,
		targetLanguages,
		inputLanguageStore,
		targetLanguageStore
	} from '$lib/languageSettings.svelte';

	// Language endonyms -- shown in their own language regardless of the
	// current interface language, same convention as native OS language
	// pickers (and consistent with ThemeSwitcher showing theme names
	// untranslated). Only used for the interface-language picker; input/
	// target language options are shown translated into the current
	// interface language instead, since those aren't a "pick your own
	// language" identity choice.
	const localeNames: Record<Locale, string> = {
		en: 'English',
		es: 'Español'
	};

	let open = $state(false);
	let rootEl: HTMLDivElement | undefined = $state();

	function toggle() {
		open = !open;
	}

	function selectInterfaceLanguage(locale: Locale) {
		if (locale !== getLocale()) setLocale(locale);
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

<div class="settings-menu" bind:this={rootEl}>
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
							onclick={() => inputLanguageStore.set(language)}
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
							onclick={() => targetLanguageStore.set(language)}
						>
							{languageDisplayName(language, getLocale())}
						</button>
					{/each}
				</div>
			</div>
		</div>
	{/if}
</div>

<style>
	.settings-menu {
		position: relative;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}

	.trigger {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		padding: 0.35rem 0.6rem;
		cursor: pointer;
	}

	.icon {
		font-size: 0.85rem;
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
		border-radius: 4px;
		box-shadow: 0 8px 24px rgba(0, 0, 0, 0.35);
	}

	.group {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
	}

	.group-label {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.65rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.chip-row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
	}

	.chip {
		font-family: var(--font-body);
		font-size: 0.75rem;
		letter-spacing: 0;
		text-transform: none;
		color: var(--text-color);
		background: var(--bg-color);
		border: 1px solid var(--sub-color);
		border-radius: 999px;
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
</style>
