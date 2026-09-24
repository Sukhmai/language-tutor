<script lang="ts">
	import { enhance } from '$app/forms';
	import { onMount } from 'svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { inputLanguageStore, targetLanguageStore } from '$lib/languageSettings.svelte';
	import {
		isInputLanguage,
		isTargetLanguage,
		languageDisplayName
	} from '$lib/languages';
	import type { ActionData, PageData } from './$types';

	let { data, form }: { data: PageData; form: ActionData } = $props();
	let submitting = $state(false);

	const locale = getLocale();
	const inputLanguageOptions = ['es', 'en'].map((code) => ({
		code,
		available: data.supportedCourses.some((pair) => pair.language === code)
	}));
	const targetLanguageOptions = ['en', 'es'].map((code) => ({
		code,
		available: data.supportedCourses.some((pair) => pair.targetLanguage === code)
	}));

	onMount(() => {
		const active = data.activeCourse;
		if (active && data.supportedCourses.some((pair) => pair.language === active.language && pair.targetLanguage === active.targetLanguage)) {
			inputLanguageStore.set(active.language as 'es' | 'en');
			targetLanguageStore.set(active.targetLanguage as 'en' | 'es');
		} else if (!data.supportedCourses.some((pair) => pair.language === inputLanguageStore.current && pair.targetLanguage === targetLanguageStore.current)) {
			inputLanguageStore.set('es');
			targetLanguageStore.set('en');
		}
	});

	function optionLabel(code: string, available: boolean): string {
		const name = languageDisplayName(code, locale);
		return available ? name : m.languageOptionComingSoon({ language: name });
	}

	function onInputLanguageChange(event: Event) {
		const value = (event.currentTarget as HTMLSelectElement).value;
		if (!isInputLanguage(value)) return;
		const pair = data.supportedCourses.find((course) => course.language === value);
		if (pair) {
			inputLanguageStore.set(value);
			targetLanguageStore.set(pair.targetLanguage as 'en' | 'es');
		}
	}

	function onTargetLanguageChange(event: Event) {
		const value = (event.currentTarget as HTMLSelectElement).value;
		if (!isTargetLanguage(value)) return;
		const pair = data.supportedCourses.find((course) => course.targetLanguage === value);
		if (pair) {
			targetLanguageStore.set(value);
			inputLanguageStore.set(pair.language as 'es' | 'en');
		}
	}
</script>

<svelte:head>
	<title>{m.newTextHeading()} · {APP_NAME}</title>
</svelte:head>

<main>
	<div class="panel">
		<header class="intro">
			<h1>{m.newTextHeading()}</h1>
			<p class="lede">{m.newTextIntro()}</p>
		</header>

		<form
			method="POST"
			action="?/submitUrl"
			use:enhance={() => {
				submitting = true;
				return async ({ update }) => {
					await update();
					submitting = false;
				};
			}}
		>
			<input
				type="url"
				name="url"
				class="content-input url-input"
				placeholder={m.urlPlaceholder()}
				disabled={submitting}
				required
			/>

			<div class="lang-row">
				<label class="lang-field">
					<span>{m.inputLanguageLabel()}</span>
					<select
						name="language"
						value={inputLanguageStore.current}
						onchange={onInputLanguageChange}
						disabled={submitting}
					>
						{#each inputLanguageOptions as option (option.code)}
							<option value={option.code} disabled={!option.available}>
								{optionLabel(option.code, option.available)}
							</option>
						{/each}
					</select>
				</label>

				<label class="lang-field">
					<span>{m.targetLanguageLabel()}</span>
					<select
						name="targetLanguage"
						value={targetLanguageStore.current}
						onchange={onTargetLanguageChange}
						disabled={submitting}
					>
						{#each targetLanguageOptions as option (option.code)}
							<option value={option.code} disabled={!option.available}>
								{optionLabel(option.code, option.available)}
							</option>
						{/each}
					</select>
				</label>
			</div>

			{#if form?.message}
				<p class="error">{form.message}</p>
			{/if}
			<button type="submit" class="submit-button" disabled={submitting}>
				{submitting ? m.submittingButton() : m.submitButton()}
			</button>
		</form>
	</div>
</main>

<style>
	main {
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		justify-content: center;
		min-height: 100vh;
		padding: 2rem 1.5rem;
	}

	.panel {
		width: 100%;
		max-width: 40rem;
		margin: 0 auto;
	}

	.intro {
		margin-bottom: 1.75rem;
	}

	h1 {
		margin: 0 0 0.6rem;
		font-family: var(--font-display);
		font-size: 1.6rem;
		font-weight: 600;
		color: var(--text-color);
	}

	.lede {
		margin: 0;
		font-family: var(--font-body);
		font-size: 0.95rem;
		line-height: 1.55;
		color: var(--sub-color);
	}

	form {
		display: flex;
		flex-direction: column;
		gap: 0.85rem;
	}

	.content-input {
		width: 100%;
		font-family: var(--font-body);
		font-size: 1rem;
		line-height: 1.6;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 6px;
		padding: 0.75rem 0.9rem;
		resize: none;
		overflow-y: auto;
		min-height: 8rem;
		max-height: 60vh;
	}

	.url-input {
		min-height: 0;
		height: auto;
		padding: 0.65rem 0.9rem;
	}

	.content-input::placeholder {
		color: var(--sub-color);
	}

	.content-input:focus {
		outline: none;
		border-color: var(--main-color);
	}

	.lang-row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.85rem;
	}

	.lang-field {
		flex: 1 1 12rem;
		display: flex;
		flex-direction: column;
		gap: 0.35rem;
	}

	.lang-field span {
		font-family: var(--font-mono);
		font-size: 0.65rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.lang-field select {
		width: 100%;
		font-family: var(--font-body);
		font-size: 0.95rem;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 6px;
		padding: 0.55rem 0.9rem;
		cursor: pointer;
	}

	.lang-field select:focus {
		outline: none;
		border-color: var(--main-color);
	}

	.lang-field select:disabled {
		cursor: not-allowed;
		opacity: 0.6;
	}

	.error {
		margin: 0;
		font-family: var(--font-body);
		font-size: 0.85rem;
		color: var(--error-color);
	}

	.submit-button {
		align-self: center;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--bg-color);
		background: var(--main-color);
		border: 1px solid var(--main-color);
		border-radius: 4px;
		padding: 0.55rem 1.25rem;
		cursor: pointer;
	}

	.submit-button:disabled {
		background: none;
		color: var(--sub-color);
		border-color: var(--sub-color);
		cursor: not-allowed;
	}

	@media (max-width: 700px) {
		main {
			/* Center in the gap between the 44px fixed top bar and the fixed
			   bottom nav, rather than the full viewport. */
			min-height: calc(100vh - 44px - env(safe-area-inset-top, 0));
			padding: 2rem 1.25rem;
			padding-bottom: calc(2rem + var(--app-nav-mobile-height));
		}
	}
</style>
