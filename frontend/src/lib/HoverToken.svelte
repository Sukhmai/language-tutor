<script lang="ts">
	import { deserialize } from '$app/forms';
	import { invalidate } from '$app/navigation';
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import { posLabel, tenseLabel, moodLabel, personLabel, numberLabel } from '$lib/wordLabels';
	import { m } from '$lib/paraglide/messages.js';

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
	// Status is "new" | "learning" | "known", or undefined when unsaved.
	const status = $derived(savedLemmas[token.lemma]);
	const isSaved = $derived(status !== undefined);
	const showPersistentMark = $derived(isSaved && status !== 'known');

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

	// Rank 1 = most frequent lemma. Word frequency is long-tailed, so scale
	// the bar logarithmically against the size of the seeded es_50k list
	// (lemma_frequencies ranks can't exceed it) rather than linearly --
	// otherwise nearly every real-world word crowds into a sliver near zero.
	//
	// A pure log ratio compresses evenly per order of magnitude, so e.g.
	// rank 15 vs. rank 185 -- both words any learner already knows -- look
	// nearly as different as rank 5000 vs. 50000. RANK_GAMMA reshapes the
	// curve (same idea as gamma correction for perceived brightness/
	// loudness) to keep familiar words reading as clearly full without
	// changing their relative order -- rarer still always fills less.
	const MAX_FREQUENCY_RANK = 50000;
	const RANK_GAMMA = 0.5;
	const rankRatio = $derived(
		token.frequencyRank > 0
			? (1 - Math.log(token.frequencyRank) / Math.log(MAX_FREQUENCY_RANK)) ** RANK_GAMMA
			: 0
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
	class:saved={showPersistentMark}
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
			{/if}
			{#if token.translation}
				<p class="lemma">{token.translation}</p>
			{:else}
				<p class="lemma lemma-muted">{token.lemma}</p>
			{/if}
			{#if token.altTranslations.length > 0}
				<p class="alt-senses">{m.alsoLabel()}: {token.altTranslations.join(', ')}</p>
			{/if}
			{#if glossParts.length > 0}
				<div class="gloss">
					{#each glossParts as part (part.category)}
						<span class="chip chip-{part.category}">{part.label}</span>
					{/each}
				</div>
			{/if}
			{#if token.frequencyRank > 0}
				<div class="freq" title={`rank ${token.frequencyRank} of known lemmas`}>
					<span class="freq-track">
						<span class="freq-fill" style={`width: ${rankRatio * 100}%`}></span>
					</span>
					<span class="freq-label">#{token.frequencyRank}</span>
				</div>
			{/if}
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
		text-decoration-color: transparent;
		text-decoration-thickness: 2px;
		text-underline-offset: 3px;
		transition: text-decoration-color 120ms ease;
	}

	/* Persistent marker: this lemma is saved and not yet mastered. Distinct
	   from the hover color so a saved-but-not-hovered word still reads
	   differently from one you're just glancing at. */
	.token.saved {
		text-decoration-color: var(--sub-color);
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

	.save-icon {
		position: absolute;
		top: 0.5rem;
		right: 0.6rem;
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

	.lemma {
		margin: 0;
		padding-right: 1.25rem;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 1.05rem;
		color: var(--text-color);
	}

	.lemma-muted {
		color: var(--sub-color);
	}

	.alt-senses {
		margin: 0.15rem 0 0;
		font-size: 0.75rem;
		color: var(--sub-color);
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

	.freq {
		margin-top: 0.5rem;
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	.freq-track {
		flex: 1;
		height: 4px;
		background: rgba(237, 227, 208, 0.15);
		border-radius: 2px;
		overflow: hidden;
	}

	.freq-fill {
		display: block;
		height: 100%;
		background: var(--caret-color);
	}

	.freq-label {
		font-family: var(--font-mono);
		font-size: 0.65rem;
		color: var(--sub-color);
		white-space: nowrap;
	}
</style>
