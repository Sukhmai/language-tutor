<script lang="ts">
	// Language filter chips for the Vocab and Practice rails. Shown only once
	// the learner has texts in more than one language; a chip sets ?lang=, which
	// the server loads read (see lib/server/studyLanguage.ts). Chip pattern: SettingsMenu.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { languageEndonym } from '$lib/languages';
	import { m } from '$lib/paraglide/messages.js';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';

	let { compact = false }: { compact?: boolean } = $props();

	const languages = $derived((page.data.studyLanguages ?? []) as string[]);
	const active = $derived<string>(page.data.studyLanguage);

	function select(code: string) {
		const next = new URL(page.url);
		if (next.searchParams.get('lang') === code) return;
		next.searchParams.set('lang', code);
		void goto(next, { keepFocus: true, noScroll: true });
	}
</script>

{#if languages.length > 1}
	<div class="language-filter" class:compact>
		{#if !compact}
			<Eyebrow>{m.languageFilterLabel()}</Eyebrow>
		{/if}
		<div class="chip-row" role={compact ? 'group' : undefined} aria-label={compact ? m.languageFilterLabel() : undefined}>
			{#each languages as code (code)}
				<button
					type="button"
					class="chip"
					class:active={code === active}
					aria-pressed={code === active}
					onclick={() => select(code)}
				>
					{languageEndonym(code)}
				</button>
			{/each}
		</div>
	</div>
{/if}

<style>
	.language-filter {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
		margin: 0 0 1rem;
	}

	.language-filter.compact {
		margin: 0.6rem 0 0;
	}

	.compact .chip-row {
		gap: 0.3rem;
	}

	.compact .chip {
		padding: 0.15rem 0.5rem;
		font-size: var(--text-label-sm);
	}

	.chip-row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
	}

	.chip {
		padding: 0.3rem 0.7rem;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-pill);
		background: var(--bg-color);
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
		cursor: pointer;
	}

	.chip:hover {
		border-color: var(--main-color);
	}

	.chip.active {
		border-color: var(--main-color);
		background: color-mix(in srgb, var(--main-color) 20%, transparent);
		color: var(--main-color);
	}

	.chip:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}
</style>
