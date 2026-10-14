<script lang="ts">
	// Prompt raised when audio has multiple plausible study languages.
	// AssemblyAI's top candidate is pre-selected. Same surface
	// recipe as WelcomeLanguagePicker: a centered dialog on desktop, a SheetShell
	// bottom sheet on mobile. The pipeline is paused on this answer, so there is
	// no close button and Escape does nothing.

	import SheetShell from '$lib/SheetShell.svelte';
	import Button from '$lib/ui/Button.svelte';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';
	import LanguageOption from '$lib/ui/LanguageOption.svelte';
	import { mobile } from '$lib/mobile.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { welcomeLanguages } from '$lib/welcomeChoice';
	import { captureAnalytics } from '$lib/analytics';
	import { tick } from 'svelte';

	let {
		open,
		detected,
		candidates,
		onConfirm
	}: {
		open: boolean;
		/** the provider's guess, pre-selected */
		detected: string;
		candidates: string[];
		/** resolves once the answer is saved; rejects to show the retry error */
		onConfirm: (language: string) => Promise<void>;
	} = $props();

	let chosen = $state<string | undefined>();
	let waiting = $state(false);
	let failed = $state(false);
	let showAll = $state(false);
	const suggested = $derived(candidates.filter((code) => welcomeLanguages.includes(code as (typeof welcomeLanguages)[number])));
	const visibleLanguages = $derived(showAll || suggested.length === 0 ? welcomeLanguages : suggested);
	$effect(() => {
		if (open) {
			chosen = detected || suggested[0];
			captureAnalytics('video language prompted', { language: detected || suggested[0], candidate_count: suggested.length });
		}
	});

	async function submit() {
		if (!chosen || waiting) return;
		waiting = true;
		failed = false;
		try {
			await onConfirm(chosen);
		} catch {
			failed = true;
			captureAnalytics('video language confirmation failed', { language: chosen });
		} finally {
			waiting = false;
		}
	}

	let dialogEl: HTMLElement | undefined = $state();
	let sheetEl: HTMLElement | undefined = $state();
	const root = $derived(mobile.active ? sheetEl : dialogEl);

	$effect(() => {
		if (!open) return;
		const previousOverflow = document.body.style.overflow;
		document.body.style.overflow = 'hidden';
		void tick().then(() => root?.querySelector<HTMLButtonElement>('.option.current')?.focus());
		return () => {
			document.body.style.overflow = previousOverflow;
		};
	});

	function trapFocus(event: KeyboardEvent) {
		if (event.key !== 'Tab' || !root) return;
		const focusable = Array.from(root.querySelectorAll<HTMLElement>('button:not([disabled])'));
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

{#snippet options()}
	<p class="body">{m.languageConfirmBody()}</p>
	<div class="options" role="group" aria-label={m.languageConfirmTitle()}>
		{#each visibleLanguages as code (code)}
			<LanguageOption
				{code}
				selected={code === chosen}
				disabled={waiting}
				hint={code === detected ? m.languageConfirmDetected() : undefined}
				onclick={() => (chosen = code)}
			/>
		{/each}
	</div>
	{#if !showAll && suggested.length > 0}
		<Button variant="ghost" full disabled={waiting} onclick={() => (showAll = true)}>
			{m.languageConfirmOther()}
		</Button>
	{/if}
	{#if failed}
		<p class="error" role="alert">{m.languageConfirmFailed()}</p>
	{/if}
	<Button full size={mobile.active ? 'touch' : 'compact'} {waiting} disabled={!chosen} onclick={submit}>
		{m.languageConfirmContinue()}
	</Button>
{/snippet}

{#if mobile.active}
	<SheetShell
		bind:sheetEl
		id="language-confirm-sheet"
		label={m.languageConfirmTitle()}
		role="dialog"
		modal
		motion="modal"
		{open}
		scrimVisible={open}
		onScrimClick={() => {}}
		ariaHidden={!open}
		inert={!open}
		zIndex={22}
		onSheetKeydown={trapFocus}
	>
		{#snippet header()}
			<div class="sheet-head">
				<Eyebrow>{m.languageConfirmEyebrow()}</Eyebrow>
				<h2>{m.languageConfirmTitle()}</h2>
			</div>
		{/snippet}
		<div class="sheet-body">{@render options()}</div>
	</SheetShell>
{:else if open}
	<div class="backdrop">
		<div
			bind:this={dialogEl}
			class="dialog"
			role="dialog"
			aria-modal="true"
			aria-labelledby="language-confirm-title"
			tabindex="-1"
			onkeydown={trapFocus}
		>
			<header>
				<Eyebrow>{m.languageConfirmEyebrow()}</Eyebrow>
				<h2 id="language-confirm-title">{m.languageConfirmTitle()}</h2>
			</header>
			{@render options()}
		</div>
	</div>
{/if}

<style>
	.backdrop {
		position: fixed;
		inset: 0;
		z-index: 50;
		display: grid;
		place-items: center;
		padding: 1rem;
		background: color-mix(in srgb, var(--bg-color) 78%, transparent);
	}

	.dialog {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		width: min(460px, calc(100vw - 2rem));
		padding: 1.25rem;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		box-shadow: var(--elev-dialog);
	}

	header,
	.sheet-head {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.sheet-head {
		padding: 6px 16px 12px;
	}

	.sheet-body {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		padding: 0 16px 16px;
	}

	h2 {
		margin: 0;
		font-family: var(--font-display);
		font-size: var(--text-title-md);
		font-weight: 500;
		line-height: 1.2;
	}

	.body {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		line-height: var(--leading-body);
		color: var(--text-color);
		text-wrap: pretty;
	}

	.options {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0.5rem;
	}

	.error {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--error-color);
	}
</style>
