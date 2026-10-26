<script lang="ts">
	import { tick } from 'svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { charSet, formsFor, insertAt, replacePrev, type Edit } from './accentKeys';

	// One row of special-character keys tied to the focused answer field. The
	// full set by default; when the character before the caret can take an
	// accent, it narrows to that letter's forms and tapping one replaces it.
	let {
		input,
		language,
		value = $bindable(''),
		variant = 'inline'
	}: {
		input: HTMLInputElement | HTMLTextAreaElement | undefined;
		language: string;
		value: string;
		variant?: 'dock' | 'inline';
	} = $props();

	let caret = $state(0);
	let dismissed = $state(false);
	let focused = $state(false);
	// Bottom of the visual viewport, so the dock rides on top of the keyboard.
	let dockBottom = $state(0);

	const set = $derived(charSet(language));
	const prev = $derived(value.slice(0, caret).slice(-1));
	const forms = $derived(formsFor(prev, language));
	const mode = $derived(forms && !dismissed ? 'forms' : 'full');
	const shown = $derived(mode === 'forms' && forms ? forms : set);
	const visible = $derived(set.length > 0 && (variant === 'inline' || focused));

	function syncCaret(event?: Event) {
		if (!input) return;
		const next = input.selectionStart ?? input.value.length;
		if (next !== caret || event?.type === 'input') dismissed = false;
		caret = next;
	}

	$effect(() => {
		const el: HTMLElement | undefined = input;
		if (!el) return;
		focused = document.activeElement === el;
		syncCaret();
		const sync = (event: Event) => syncCaret(event);
		const onFocus = () => {
			focused = true;
			syncCaret();
		};
		const onBlur = () => (focused = false);
		const onKeydown = (event: KeyboardEvent) => {
			if (!event.altKey || event.ctrlKey || event.metaKey || mode !== 'forms' || !forms) return;
			const match = /^Digit([1-9])$/.exec(event.code);
			const form = match ? forms[Number(match[1]) - 1] : undefined;
			if (form === undefined) return;
			event.preventDefault();
			pickForm(form);
		};
		const events = ['input', 'select', 'keyup', 'click'] as const;
		for (const name of events) el.addEventListener(name, sync);
		el.addEventListener('focus', onFocus);
		el.addEventListener('blur', onBlur);
		el.addEventListener('keydown', onKeydown as EventListener);
		return () => {
			for (const name of events) el.removeEventListener(name, sync);
			el.removeEventListener('focus', onFocus);
			el.removeEventListener('blur', onBlur);
			el.removeEventListener('keydown', onKeydown as EventListener);
		};
	});

	$effect(() => {
		if (variant !== 'dock') return;
		const vv = window.visualViewport;
		if (!vv) return;
		const place = () => (dockBottom = Math.max(0, window.innerHeight - (vv.height + vv.offsetTop)));
		place();
		vv.addEventListener('resize', place);
		vv.addEventListener('scroll', place);
		return () => {
			vv.removeEventListener('resize', place);
			vv.removeEventListener('scroll', place);
		};
	});

	async function apply(edit: Edit) {
		if (!input) return;
		value = edit.value;
		caret = edit.caret;
		dismissed = false;
		await tick();
		input.setSelectionRange(edit.caret, edit.caret);
	}

	function pickFull(ch: string) {
		if (!input) return;
		void apply(insertAt(value, input.selectionStart ?? value.length, input.selectionEnd ?? value.length, ch));
	}

	function pickForm(ch: string) {
		void apply(replacePrev(value, caret, ch));
	}

	// Keys must never steal focus from the field.
	function keep(event: Event) {
		event.preventDefault();
	}
</script>

{#if visible}
	<div
		class="accent-row {variant}"
		class:forms={mode === 'forms'}
		style={variant === 'dock' ? `bottom: ${dockBottom}px` : undefined}
		role="group"
		aria-label={mode === 'forms' ? m.accentFormsLabel() : m.accentRowLabel()}
	>
		{#if mode === 'forms'}
			{#each shown as ch, i (ch)}
				<button
					type="button"
					class="key form"
					aria-pressed={ch === prev}
					aria-label={m.accentUse({ char: ch, shortcut: `Alt+${i + 1}` })}
					aria-keyshortcuts={variant === 'inline' ? `Alt+${i + 1}` : undefined}
					class:current={ch === prev}
					onpointerdown={keep}
					onmousedown={keep}
					onclick={() => pickForm(ch)}
				>
					{#if variant === 'inline'}<span class="badge" aria-hidden="true">{i + 1}</span>{/if}{ch}
				</button>
			{/each}
		{:else}
			{#each shown as ch (ch)}
				<button
					type="button"
					class="key"
					aria-label={m.accentInsert({ char: ch })}
					onpointerdown={keep}
					onmousedown={keep}
					onclick={() => pickFull(ch)}>{ch}</button
				>
			{/each}
		{/if}
		{#if mode === 'forms'}
			<button
				type="button"
				class="all"
				onpointerdown={keep}
				onmousedown={keep}
				onclick={() => (dismissed = true)}>{m.accentAll()}</button
			>
			{#if variant === 'inline'}<span class="hint" aria-hidden="true">{m.accentHint()}</span>{/if}
		{/if}
	</div>
{/if}

<style>
	.accent-row {
		display: flex;
		gap: 6px;
		box-sizing: border-box;
	}

	.key {
		font-family: var(--font-body);
		color: var(--text-color);
		border: 1px solid var(--rule);
		border-radius: var(--radius-sm);
		padding: 0;
		cursor: pointer;
	}

	.key.current {
		background: var(--main-color);
		color: var(--bg-color);
		border-color: var(--main-color);
	}

	.all {
		margin-left: auto;
		border: 0;
		background: none;
		cursor: pointer;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--main-color);
	}

	/* Docked above the on-screen keyboard (mobile). */
	.dock {
		position: fixed;
		left: 0;
		right: 0;
		z-index: 50;
		padding: 6px;
		overflow-x: auto;
		scrollbar-width: none;
		background: var(--sub-alt-color);
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
	}

	.dock::-webkit-scrollbar {
		display: none;
	}

	.dock .key {
		flex: 1 0 36px;
		height: 44px;
		font-size: var(--text-title-md);
		background: var(--bg-color);
	}

	.dock .key.form {
		flex: 0 0 52px;
	}

	.dock .key.current {
		background: var(--main-color);
	}

	.dock .key:active {
		background: var(--main-color);
		color: var(--bg-color);
		border-color: var(--main-color);
	}

	.dock .all {
		height: 44px;
		padding: 0 12px;
		flex: 0 0 auto;
	}

	/* Under the field (desktop). */
	.inline {
		flex-wrap: wrap;
		align-items: center;
		min-height: 36px;
	}

	.inline .key {
		position: relative;
		width: 36px;
		height: 36px;
		font-size: var(--text-title-sm);
		background: transparent;
	}

	.inline .key.form {
		width: 44px;
	}

	.inline .key.current {
		background: var(--main-color);
	}

	.inline .key:hover {
		border-color: var(--main-color);
	}

	.badge {
		position: absolute;
		top: 2px;
		left: 4px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		line-height: 1;
		color: var(--sub-color);
	}

	.current .badge {
		color: var(--sub-alt-color);
	}

	.inline .all {
		margin-left: 0;
		height: 36px;
		padding: 0 8px;
	}

	.hint {
		margin-left: auto;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--dim);
	}
</style>
