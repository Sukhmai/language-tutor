<script lang="ts">
	import { deserialize } from '$app/forms';
	import { invalidate } from '$app/navigation';
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import {
		posLabel,
		tenseLabel,
		moodLabel,
		personLabel,
		numberLabel,
		statusUnderlineOpacity,
		statusLabel
	} from '$lib/wordLabels';
	import { m } from '$lib/paraglide/messages.js';
	import WordCard from '$lib/WordCard.svelte';

	let {
		token,
		textId,
		savedLemmas
	}: { token: Token; textId: string; savedLemmas: Record<string, string> } = $props();

	let active = $state(false);
	let wrapperEl: HTMLSpanElement | undefined = $state();
	let cardEl: HTMLDivElement | undefined = $state();
	let shift = $state(0);
	let saving = $state(false);
	let iconPop = $state(false);

	// Read from the passage-wide savedLemmas map (shared across every
	// HoverToken instance) rather than local state, so saving/unsaving one
	// occurrence of a lemma is reflected on every occurrence immediately.
	// Status is one of internal/review.MasteryTiers' names ("learning" |
	// "familiar" | "strong" | "known"), or "new"/undefined when unsaved.
	const status = $derived(savedLemmas[token.lemma]);
	const isSaved = $derived(status !== undefined);
	// Mirrors the vocab dashboard's STATUS_COLOR_VAR so a word's tier reads
	// the same color wherever it's shown.
	const STATUS_COLOR_VAR: Record<string, string> = {
		new: '--sub-color',
		learning: '--sub-color',
		familiar: '--label-tense',
		strong: '--label-number',
		known: '--main-color'
	};
	// Fades toward 0 as mastery climbs rather than switching off at a
	// single "known" cutoff -- see wordLabels.ts's STATUS_UNDERLINE_OPACITY.
	const underlineOpacity = $derived(statusUnderlineOpacity(status));

	async function toggleSave(event: Event) {
		// The hover card lives inside this same wrapper (so its position
		// tracks the word), so a click anywhere in the read-only card would
		// otherwise bubble up as a click on the word itself.
		if (event.target !== wrapperEl) return;
		if (token.pos === 'PUNCT' || saving) return;

		const wasSaved = isSaved;
		const previousStatus = status;
		if (wasSaved) {
			delete savedLemmas[token.lemma];
		} else {
			savedLemmas[token.lemma] = 'new';
		}
		saving = true;
		iconPop = true;
		setTimeout(() => (iconPop = false), 220);

		const formData = new FormData();
		formData.set('textId', textId);
		formData.set('tokenPosition', String(token.position));

		try {
			const response = await fetch(wasSaved ? '?/unsaveWord' : '?/saveWord', {
				method: 'POST',
				body: formData
			});
			const result = deserialize(await response.text());
			if (result.type === 'failure' || result.type === 'error') {
				throw new Error('save toggle failed');
			}
			await invalidate('app:dueCount');
		} catch {
			if (previousStatus === undefined) {
				delete savedLemmas[token.lemma];
			} else {
				savedLemmas[token.lemma] = previousStatus;
			}
		} finally {
			saving = false;
		}
	}

	type GlossPart = { category: 'pos' | 'tense' | 'mood' | 'person' | 'number'; label: string };

	const glossParts = $derived(
		(
			[
				['pos', token.pos, posLabel],
				['tense', token.tense, tenseLabel],
				['mood', token.mood, moodLabel],
				['person', token.person, personLabel],
				['number', token.number, numberLabel]
			] as const
		)
			.filter(([, code]) => code !== '')
			.map(([category, code, toLabel]): GlossPart => ({ category, label: toLabel(code) }))
	);

	$effect(() => {
		if (!active || !wrapperEl || !cardEl) {
			shift = 0;
			return;
		}
		const wrapperRect = wrapperEl.getBoundingClientRect();
		const cardRect = cardEl.getBoundingClientRect();
		const center = wrapperRect.left + wrapperRect.width / 2;
		const cardLeft = center - cardRect.width / 2;
		const cardRight = center + cardRect.width / 2;
		const margin = 8;

		if (cardLeft < margin) {
			shift = margin - cardLeft;
		} else if (cardRight > window.innerWidth - margin) {
			shift = window.innerWidth - margin - cardRight;
		} else {
			shift = 0;
		}
	});

	function show() {
		active = true;
	}
	function hide() {
		active = false;
	}
</script>

<span
	bind:this={wrapperEl}
	class="token"
	class:active
	style={`--underline-opacity: ${underlineOpacity}`}
	tabindex="0"
	role="button"
	aria-pressed={token.pos !== 'PUNCT' ? isSaved : undefined}
	aria-label={token.pos !== 'PUNCT' ? (isSaved ? m.unsaveWordLabel() : m.saveWordLabel()) : undefined}
	aria-describedby={active ? `gloss-${token.start}` : undefined}
	onmouseenter={show}
	onmouseleave={hide}
	onfocus={show}
	onblur={hide}
	onclick={toggleSave}
	onkeydown={(e) => {
		if (e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			toggleSave(e);
		}
	}}
>
	{token.surface}{#if active}
		<div
			bind:this={cardEl}
			id={`gloss-${token.start}`}
			class="card"
			role="tooltip"
			style={`--shift: ${shift}px`}
		>
			{#if token.pos !== 'PUNCT'}
				<div class="card-badges">
					{#if isSaved}
						<span
							class="status-pill"
							style={`--pill-color: var(${STATUS_COLOR_VAR[status] ?? '--sub-color'})`}
						>
							{statusLabel(status)}
						</span>
					{/if}
					<svg
						class="save-icon"
						class:saved={isSaved}
						class:pop={iconPop}
						viewBox="0 0 24 24"
						width="15"
						height="15"
						aria-hidden="true"
					>
						<path
							d="M6 2.5a1.5 1.5 0 0 0-1.5 1.5v17.5l7.5-5 7.5 5V4a1.5 1.5 0 0 0-1.5-1.5H6z"
							fill={isSaved ? 'var(--sub-color)' : 'none'}
							stroke="var(--sub-color)"
							stroke-width="1.5"
							stroke-linejoin="round"
						/>
					</svg>
				</div>
			{/if}
			<WordCard
				lemma={token.lemma}
				translation={token.translation}
				altTranslations={token.altTranslations}
				frequencyRank={token.frequencyRank}
			>
				{#if glossParts.length > 0}
					<div class="gloss">
						{#each glossParts as part (part.category)}
							<span class="chip chip-{part.category}">{part.label}</span>
						{/each}
					</div>
				{/if}
			</WordCard>
		</div>
	{/if}
</span>

<style>
	.token {
		position: relative;
		display: inline-block;
		border-radius: 2px;
		cursor: pointer;
		text-decoration: underline;
		/* Persistent marker: fades from full opacity at 'learning' to none
		   at 'known' (see --underline-opacity, set per-token from
		   wordLabels.ts's statusUnderlineOpacity) rather than switching off
		   at a single cutoff, so the mark itself reflects gradual progress.
		   color-mix keeps this on the existing --sub-color var instead of
		   adding new per-theme tier colors. */
		text-decoration-color: color-mix(
			in srgb,
			var(--sub-color) calc(var(--underline-opacity, 0) * 100%),
			transparent
		);
		text-decoration-thickness: 2px;
		text-underline-offset: 3px;
		transition: text-decoration-color 120ms ease;
	}

	.token:hover,
	.token.active,
	.token:focus-visible {
		text-decoration-color: var(--main-color);
	}

	.token:focus-visible {
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
	}

	.card {
		position: absolute;
		left: calc(50% + var(--shift));
		top: calc(100% + 10px);
		transform: translateX(-50%);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		padding: 0.6rem 0.75rem;
		width: 14rem;
		box-shadow: 0 8px 24px rgba(0, 0, 0, 0.35);
		z-index: 10;
		text-align: left;
		white-space: normal;
	}

	.card-badges {
		position: absolute;
		top: 0.5rem;
		right: 0.6rem;
		display: flex;
		align-items: center;
		gap: 0.35rem;
	}

	.status-pill {
		font-family: var(--font-mono);
		font-size: 0.6rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--pill-color);
		border: 1px solid var(--pill-color);
		border-radius: 999px;
		padding: 0.1rem 0.45rem;
		white-space: nowrap;
	}

	.save-icon {
		opacity: 0.6;
		transition:
			opacity 120ms ease,
			transform 120ms ease;
	}

	.save-icon.saved {
		opacity: 1;
	}

	.save-icon.pop {
		animation: save-icon-pop 220ms ease;
	}

	@keyframes save-icon-pop {
		0% {
			transform: scale(1);
		}
		45% {
			transform: scale(1.45);
		}
		100% {
			transform: scale(1);
		}
	}

	/* Reserve space so the absolutely-positioned badges row (WordCard has no
	   notion of it) never overlaps the first line of a long translation. */
	.card :global(.lemma) {
		padding-right: 3.5rem;
	}

	.gloss {
		margin: 0.35rem 0 0;
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem;
	}

	.chip {
		font-family: var(--font-mono);
		font-size: 0.65rem;
		letter-spacing: 0.02em;
		padding: 0.1rem 0.4rem;
		border-radius: 999px;
		background: color-mix(in srgb, var(--chip-color) 18%, transparent);
		color: var(--chip-color);
		border: 1px solid color-mix(in srgb, var(--chip-color) 45%, transparent);
	}

	.chip-pos {
		--chip-color: var(--label-pos);
	}

	.chip-tense {
		--chip-color: var(--label-tense);
	}

	.chip-mood {
		--chip-color: var(--label-mood);
	}

	.chip-person {
		--chip-color: var(--label-person);
	}

	.chip-number {
		--chip-color: var(--label-number);
	}
</style>
