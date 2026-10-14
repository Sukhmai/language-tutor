<script lang="ts">
	// One selectable language card: flag mark, endonym, English-style name.
	// Shared by the welcome picker and the video language prompt so the two
	// choosers can't drift apart.
	import CourseMark from '$lib/CourseMark.svelte';
	import { languageDisplayName, languageEndonym } from '$lib/languages';
	import { getLocale } from '$lib/paraglide/runtime.js';

	type Props = {
		code: string;
		selected?: boolean;
		disabled?: boolean;
		onclick: () => void;
		/** Small mono tag after the name, e.g. "Detected". */
		hint?: string;
	};

	let { code, selected = false, disabled = false, onclick, hint }: Props = $props();
</script>

<button
	type="button"
	class="option"
	class:current={selected}
	aria-pressed={selected}
	{disabled}
	{onclick}
>
	<CourseMark {code} size={28} />
	<span class="names">
		<span class="endonym">{languageEndonym(code)}</span>
		<span class="english">{languageDisplayName(code, getLocale())}{hint ? ` · ${hint}` : ''}</span>
	</span>
</button>

<style>
	.option {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		min-height: 52px;
		padding: 0.5rem 0.625rem;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		color: var(--text-color);
		text-align: left;
		cursor: pointer;
	}

	.option:disabled {
		opacity: 0.4;
		cursor: not-allowed;
	}

	.option:hover:not(:disabled) {
		border-color: var(--main-color);
	}

	.option.current {
		border-color: var(--main-color);
		background: color-mix(in srgb, var(--main-color) 12%, var(--bg-color));
	}

	.option:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.names {
		display: flex;
		flex-direction: column;
		gap: 0.1875rem;
		min-width: 0;
	}

	.endonym {
		font-family: var(--font-body);
		font-size: var(--text-body);
	}

	.english {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}
</style>
