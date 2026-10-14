<script lang="ts">
	// The welcome picker: which language you speak, and which you are learning,
	// five choices each (nothing is guessed from the browser). A centered dialog
	// on desktop (the scrim/surface mirror HoverToken's confirm dialog) and a
	// SheetShell bottom sheet on mobile. The first pick is required, so there is
	// no close button and Escape does nothing until both have been chosen once.

	import SheetShell from '$lib/SheetShell.svelte';
	import Button from '$lib/ui/Button.svelte';
	import LanguageOption from '$lib/ui/LanguageOption.svelte';
		import { mobile } from '$lib/mobile.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { welcomeLanguages } from '$lib/welcomeChoice';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';
	import { tick } from 'svelte';

	let {
		open,
		native: initialNative,
		learning: initialLearning,
		required,
		onPick,
		onClose
	}: {
		open: boolean;
		/** the languages currently picked, if any */
		native?: string;
		learning?: string;
		/** true until both languages have been picked once */
		required: boolean;
		onPick: (native: string, learning: string) => void;
		onClose: () => void;
	} = $props();

	// Chosen but not yet confirmed; re-seeded from the props each time it opens.
	let native = $state<string | undefined>();
	let learning = $state<string | undefined>();
	$effect(() => {
		if (!open) return;
		native = initialNative;
		learning = initialLearning;
	});

	function chooseNative(code: string) {
		native = code;
		// the same language can't be both
		if (learning === code) learning = undefined;
	}

	let dialogEl: HTMLElement | undefined = $state();
	let sheetEl: HTMLElement | undefined = $state();
	const root = $derived(mobile.active ? sheetEl : dialogEl);

	$effect(() => {
		if (!open) return;
		const previousOverflow = document.body.style.overflow;
		document.body.style.overflow = 'hidden';
		void tick().then(() => {
			const target =
				root?.querySelector<HTMLButtonElement>('.option.current') ??
				root?.querySelector<HTMLButtonElement>('.option');
			target?.focus();
		});
		return () => {
			document.body.style.overflow = previousOverflow;
		};
	});

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && open && !required) onClose();
	}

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

<svelte:window onkeydown={onWindowKeydown} />

{#snippet group(label: string, selected: string | undefined, disabled: string | undefined, choose: (code: string) => void)}
	<div class="group" role="group" aria-label={label}>
		<Eyebrow>{label}</Eyebrow>
		<div class="options">
			{#each welcomeLanguages as code (code)}
				<LanguageOption
					{code}
					selected={code === selected}
					disabled={code === disabled}
					onclick={() => choose(code)}
				/>
			{/each}
		</div>
	</div>
{/snippet}

{#snippet options()}
	{@render group(m.welcomePickerNativeLabel(), native, undefined, chooseNative)}
	{@render group(m.welcomePickerLearningLabel(), learning, native, (code) => (learning = code))}
	<Button
		full
		disabled={!native || !learning}
		onclick={() => native && learning && onPick(native, learning)}
	>
		{m.welcomePickerContinue()}
	</Button>
{/snippet}

{#if mobile.active}
	<SheetShell
		bind:sheetEl
		id="welcome-language-sheet"
		label={m.welcomePickerTitle()}
		role="dialog"
		modal
		motion="modal"
		{open}
		scrimVisible={open}
		onScrimClick={() => {
			if (!required) onClose();
		}}
		ariaHidden={!open}
		inert={!open}
		zIndex={22}
		onSheetKeydown={trapFocus}
	>
		{#snippet header()}
			<div class="sheet-head">
				<Eyebrow>{m.welcomePickerEyebrow()}</Eyebrow>
				<h2>{m.welcomePickerTitle()}</h2>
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
			aria-labelledby="welcome-picker-title"
			tabindex="-1"
			onkeydown={trapFocus}
		>
			<header>
				<Eyebrow>{m.welcomePickerEyebrow()}</Eyebrow>
				<h2 id="welcome-picker-title">{m.welcomePickerTitle()}</h2>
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

	.group {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.options {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0.5rem;
	}
</style>
