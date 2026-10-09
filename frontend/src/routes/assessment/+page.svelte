<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { deserialize } from '$app/forms';
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import BrandLockup from '$lib/BrandLockup.svelte';
	import ExitControl from '$lib/ExitControl.svelte';
	import VocabMeter from '$lib/VocabMeter.svelte';
	import Button from '$lib/ui/Button.svelte';
	import { acctPrompt } from '$lib/acctPrompt.svelte';
	import { posLabel } from '$lib/wordLabels';
	import type { ProbeItem, VocabAbility } from '$lib/gen/vocab/v1/vocab_pb';
	import type { PageData } from './$types';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';

	let { data }: { data: PageData } = $props();

	// The check is a focused action owned by Vocabulary, so every exit has one
	// predictable parent instead of depending on whichever screen was visited
	// before it.
	const returnHref = '/vocab';

	let items = $state<ProbeItem[]>(untrack(() => data.items));
	let sessionId = $state(untrack(() => data.sessionId));
	const totalRounds = $derived(data.totalRounds || 1);

	// intro: how-it-works card · quiz: tapping through rounds · recap: result.
	let phase = $state<'intro' | 'quiz' | 'recap'>('intro');
	let round = $state(1);

	// Responses accumulate client-side as the user taps through the whole
	// batch -- one submit per round, not a round trip per item, so the tap feels
	// instant. The meter's estimate is the one extra request per tap, and it is
	// fire-and-forget.
	let index = $state(0);
	let responses = $state<{ itemId: string; known: boolean }[]>([]);
	// The item just answered, kept across the round boundary so the strip under
	// the card never blanks mid-check.
	let previous = $state<{ item: ProbeItem; known: boolean } | undefined>(undefined);

	let submitting = $state(false);
	let errorMessage = $state('');

	let ability = $state<VocabAbility | undefined>(undefined);
	let newlyKnownWords = $state(0);

	const currentItem = $derived(items[index]);

	// --- live meter -------------------------------------------------------
	const SHOW_METER_KEY = 'amari.assessment.showMeter';
	let showMeter = $state(true);
	let meter = $state<{ estimate: number; low: number; high: number } | undefined>(undefined);
	let fakeClaims = $state(0);
	let estimateSeq = 0;
	const canShowMeter = $derived(data.markers.length > 0);

	onMount(() => {
		try {
			showMeter = localStorage.getItem(SHOW_METER_KEY) !== 'false';
		} catch {
			// storage blocked: default on
		}
	});

	function toggleMeter() {
		showMeter = !showMeter;
		try {
			localStorage.setItem(SHOW_METER_KEY, String(showMeter));
		} catch {
			// per-viewer convenience only
		}
	}

	function applyAbility(next: VocabAbility | undefined) {
		if (!next) return;
		meter = { estimate: next.estimatedRank, low: next.estimatedRankLow, high: next.estimatedRankHigh };
	}

	// Latest request wins: a slow response for tap N must not overwrite tap N+1.
	async function refreshEstimate(answered: { itemId: string; known: boolean }[]) {
		const seq = ++estimateSeq;
		const formData = new FormData();
		formData.set('sessionId', sessionId);
		for (const r of answered) {
			formData.append('itemId', r.itemId);
			formData.append('known', String(r.known));
		}
		try {
			const response = await fetch('?/estimate', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success' || seq !== estimateSeq) return;
			const payload = result.data as { ability?: VocabAbility; fakeClaims: number };
			applyAbility(payload.ability);
			fakeClaims = payload.fakeClaims;
		} catch {
			// the meter keeps its last value
		}
	}

	function start() {
		if (phase !== 'intro') return;
		phase = 'quiz';
		if (canShowMeter) void refreshEstimate([]);
	}

	async function respond(known: boolean) {
		if (phase !== 'quiz' || submitting || !currentItem) return;
		previous = { item: currentItem, known };
		responses = [...responses, { itemId: currentItem.itemId, known }];

		if (index + 1 < items.length) {
			index += 1;
			if (canShowMeter) void refreshEstimate(responses);
			return;
		}

		submitting = true;
		errorMessage = '';

		const formData = new FormData();
		formData.set('sessionId', sessionId);
		for (const r of responses) {
			formData.append('itemId', r.itemId);
			formData.append('known', String(r.known));
		}

		try {
			const response = await fetch('?/submitProbe', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') throw new Error('submit failed');

			const payload = result.data as {
				ability?: VocabAbility;
				newlyKnownWords: number;
				nextRoundItems?: ProbeItem[];
			};

			// A non-final round returns the next batch instead of a result --
			// keep tapping through the same session rather than showing recap.
			if (payload.nextRoundItems && payload.nextRoundItems.length > 0) {
				items = payload.nextRoundItems;
				index = 0;
				responses = [];
				round += 1;
				// Round 1 is recorded now, so an empty current round still folds it in.
				if (canShowMeter) void refreshEstimate([]);
				return;
			}

			ability = payload.ability;
			newlyKnownWords = payload.newlyKnownWords;
			estimateSeq += 1; // drop any estimate still in flight; the final fit is authoritative
			applyAbility(payload.ability);
			phase = 'recap';
		} catch {
			errorMessage = m.assessmentErrorGeneric();
			// Let the user re-answer the last item instead of stranding the round.
			responses = responses.slice(0, -1);
		} finally {
			submitting = false;
		}
	}

	function isTextEntryTarget(target: EventTarget | null) {
		return (
			target instanceof HTMLInputElement ||
			target instanceof HTMLTextAreaElement ||
			(target instanceof HTMLElement && target.isContentEditable)
		);
	}

	function onKeydown(event: KeyboardEvent) {
		if (
			event.defaultPrevented ||
			event.repeat ||
			event.ctrlKey ||
			event.metaKey ||
			event.altKey ||
			isTextEntryTarget(event.target)
		) {
			return;
		}

		if (phase === 'intro' && event.key === 'Enter' && items.length > 0) {
			event.preventDefault();
			start();
		} else if (phase === 'quiz' && event.key === '1') {
			event.preventDefault();
			void respond(true);
		} else if (phase === 'quiz' && event.key === '2') {
			event.preventDefault();
			void respond(false);
		}
	}

	function playAgain() {
		// A fresh session (new items, new centre) and back to the intro.
		window.location.reload();
	}

	// --- previous-word strip ----------------------------------------------
	const previousView = $derived.by(() => {
		if (!previous) return undefined;
		const { item, known } = previous;
		if (item.itemType === 'pseudoword') {
			return {
				form: item.form,
				fake: true,
				tag: m.assessmentFakeTag(),
				definition: '',
				outcome: known ? m.assessmentOutcomeClaimed() : m.assessmentOutcomeCaught(),
				tone: known ? 'bad' : 'good'
			};
		}
		return {
			form: item.form,
			fake: false,
			tag: item.pos ? posLabel(item.pos) : '',
			definition: item.definition,
			outcome: known ? m.assessmentOutcomeKnown() : m.assessmentOutcomeUnknown(),
			tone: known ? 'good' : 'learning'
		};
	});

	// The intro steps carry inline key caps. Messages are plain strings, so the
	// placeholders are swapped for control characters and split back out here.
	const KEY_KNOW = '\u0001';
	const KEY_DONT = '\u0002';
	function withKeyCaps(text: string) {
		return text.split(/([\u0001\u0002])/).map((part) =>
			part === KEY_KNOW ? { key: '1' } : part === KEY_DONT ? { key: '2' } : { text: part }
		);
	}
	const introSteps = $derived([
		withKeyCaps(m.assessmentIntroStep1({ keyKnow: KEY_KNOW, keyDont: KEY_DONT })),
		withKeyCaps(m.assessmentIntroStep2({ keyKnow: KEY_KNOW })),
		withKeyCaps(m.assessmentIntroStep3())
	]);

	const meterShown = $derived(showMeter && canShowMeter && phase !== 'intro' && items.length > 0);

	// Finishing the probe is a strong moment to ask a guest to save progress;
	// acctPrompt keeps it from nagging (once per tab, 72h backoff, caps out).
	$effect(() => {
		if (phase === 'recap' && !page.data.hasAccount) {
			acctPrompt.maybeShow({
				hasAccount: false,
				pathname: page.url.pathname,
				threadCount: 0,
				dueCount: 0,
				trigger: 'probe_complete'
			});
		}
	});
</script>

<svelte:head>
	<title>{m.assessmentEyebrow()} · {APP_NAME}</title>
</svelte:head>

<svelte:window onkeydown={onKeydown} />

<div class="stage">
	<div class="top-bar">
		{#if phase === 'quiz' && canShowMeter}
			<button
				type="button"
				class="meter-toggle"
				role="switch"
				aria-checked={showMeter}
				onclick={toggleMeter}
			>
				<span class="switch" class:on={showMeter} aria-hidden="true"><span class="knob"></span></span>
				{m.assessmentMeterToggle()}
			</button>
		{/if}
		<ExitControl href={returnHref} label={m.exitLabel()} />
	</div>

	<div class="layout" class:with-meter={meterShown}>
		<div class="centre">
			{#if phase === 'intro' && items.length > 0}
				<!-- The one full-size lockup in the product: the check is the one screen
				     a first-time learner reliably meets before any of their own material
				     exists, so the brand takes the full width of attention -- but only at
				     the entry moment, not once they are tapping through items. -->
				<div class="brand-intro">
					<BrandLockup size={44} wordmarkSize="2.25rem" />
				</div>
			{/if}

			{#if items.length === 0}
				<div class="session-card recap-card">
					<p class="error">{m.assessmentErrorNoItems()}</p>
				</div>
			{:else if phase === 'intro'}
				<div class="session-card">
					<div class="intro-head">
						<Eyebrow size="md" tone="main"><span class="dot" aria-hidden="true"></span>{m.assessmentIntroEyebrow()}</Eyebrow>
						<h1 class="intro-title">{m.assessmentIntroTitle()}</h1>
					</div>
					<ol class="steps">
						{#each introSteps as step, i (i)}
							<li class="step">
								<span class="step-number">0{i + 1}</span>
								<p>
									{#each step as part, j (j)}
										{#if 'key' in part}<kbd class="keycap">{part.key}</kbd>{:else}{part.text}{/if}
									{/each}
								</p>
							</li>
						{/each}
					</ol>
					<div class="actions end">
						<Button onclick={start}><kbd class="enter-key">Enter</kbd>{m.assessmentStart()}</Button>
					</div>
				</div>
			{:else if phase === 'recap'}
				<div class="session-card recap-card">
					<p class="recap-title">{m.assessmentRecapTitle()}</p>
					<div class="recap-stats">
						<div class="stat">
							<span class="stat-value">{ability?.estimatedRank?.toLocaleString() ?? '--'}</span>
							<span class="stat-label">{m.assessmentRecapRankLabel()}</span>
						</div>
						<div class="stat">
							<span class="stat-value">{newlyKnownWords.toLocaleString()}</span>
							<span class="stat-label">{m.assessmentRecapNewWordsLabel()}</span>
						</div>
					</div>
					{#if ability}
						<p class="recap-range">
							{m.assessmentRecapRangeNote({
								low: ability.estimatedRankLow.toLocaleString(),
								high: ability.estimatedRankHigh.toLocaleString()
							})}
						</p>
					{/if}
					{#if newlyKnownWords === 0}
						<p class="recap-note">{m.assessmentRecapLowConfidenceNote()}</p>
					{/if}
					<div class="actions">
						<Button href={returnHref}>{m.assessmentRecapDoneButton()}</Button>
						<Button variant="secondary" onclick={playAgain}>{m.assessmentRecapAgainButton()}</Button>
					</div>
				</div>
			{:else if currentItem}
				<Eyebrow size="md">
					{#if totalRounds > 1}
						<span class="round">{m.assessmentRound({ round, total: totalRounds })}</span><span aria-hidden="true">·</span>
					{/if}
					{m.assessmentItemCount({ current: index + 1, total: items.length })}
				</Eyebrow>

				<div class="session-card">
					<p class="prompt-form">{currentItem.form}</p>
					<p class="prompt-hint">{m.assessmentPromptKnow()}</p>

					<div class="tap-actions">
						<button
							type="button"
							class="tap-button know"
							disabled={submitting}
							aria-keyshortcuts="1"
							onclick={() => respond(true)}
						>
							<span>{m.assessmentKnowButton()}</span>
							<kbd>1</kbd>
						</button>
						<button
							type="button"
							class="tap-button dont-know"
							disabled={submitting}
							aria-keyshortcuts="2"
							onclick={() => respond(false)}
						>
							<span>{m.assessmentDontKnowButton()}</span>
							<kbd>2</kbd>
						</button>
					</div>

					{#if errorMessage}
						<p class="error">{errorMessage}</p>
					{/if}
				</div>

				{#if previousView}
					<div class="previous">
						<Eyebrow>{m.assessmentPrevious()}</Eyebrow>
						<span class="previous-word">
							<span class="previous-form" class:fake={previousView.fake}>{previousView.form}</span>
							{#if previousView.tag}
								<span class="previous-tag" class:fake={previousView.fake}>{previousView.tag}</span>
							{/if}
							{#if previousView.definition}
								<span class="previous-definition">{previousView.definition}</span>
							{/if}
						</span>
						<span class="outcome {previousView.tone}">
							<span class="outcome-mark" aria-hidden="true"></span>{previousView.outcome}
						</span>
					</div>
				{/if}
			{/if}
		</div>

		{#if meterShown}
			<div class="meter-col">
				<VocabMeter
					estimate={meter?.estimate ?? null}
					low={meter?.low ?? 0}
					high={meter?.high ?? 0}
					markers={data.markers}
					{fakeClaims}
				/>
			</div>
		{/if}
	</div>
</div>

<style>
	.stage {
		position: relative;
		min-height: 100vh;
		padding: 4rem 1.5rem;
		box-sizing: border-box;
	}

	/* Exit returns to wherever the study panel was when this session was
	   launched, not a hardcoded '/'. The meter toggle sits to its left. */
	.top-bar {
		position: absolute;
		top: 1.25rem;
		right: 1.25rem;
		z-index: 2;
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	/* The centre column stays put whether or not the meter is showing: the side
	   columns are equal, and the meter hangs off the right one. */
	.layout {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(0, 39rem) minmax(0, 1fr);
		align-items: center;
		min-height: calc(100vh - 8rem);
	}

	.centre {
		grid-column: 2;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 1.25rem;
		min-width: 0;
	}

	.meter-col {
		grid-column: 3;
		padding-left: 3rem;
		min-width: 0;
	}

	.meter-toggle {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		height: 30px;
		box-sizing: border-box;
		padding: 0.3rem 0.6rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		border-radius: var(--radius-sm);
		background: var(--sub-alt-color);
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		cursor: pointer;
	}

	.meter-toggle:hover,
	.meter-toggle:focus-visible {
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.meter-toggle:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.switch {
		position: relative;
		display: inline-block;
		width: 22px;
		height: 12px;
		border-radius: var(--radius-pill);
		background: var(--sub-color);
		transition: background 200ms ease;
	}

	.switch.on {
		background: var(--label-number);
	}

	.knob {
		position: absolute;
		top: 2px;
		left: 2px;
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--bg-color);
		transition: left 200ms ease;
	}

	.switch.on .knob {
		left: 12px;
	}

	.brand-intro {
		display: flex;
		justify-content: center;
	}

	.session-card {
		width: 100%;
		max-width: 39rem;
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
		box-sizing: border-box;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		padding: 2.25rem 2rem;
	}

	.round {
		color: var(--main-color);
	}

	.intro-head {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.6rem;
		text-align: center;
	}

	.dot {
		width: 6px;
		height: 6px;
		border-radius: 50%;
		background: var(--main-color);
	}

	.intro-title {
		margin: 0;
		font-family: var(--font-display);
		font-size: var(--text-title-md);
		font-weight: 400;
		line-height: 1.15;
		color: var(--text-color);
		text-wrap: pretty;
	}

	.steps {
		display: flex;
		flex-direction: column;
		margin: 0;
		padding: 0;
		list-style: none;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
	}

	.step {
		display: grid;
		grid-template-columns: 2rem minmax(0, 1fr);
		gap: 0.75rem;
		padding: 0.85rem 0;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
	}

	.step-number {
		padding-top: 0.15rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--sub-color);
	}

	.step p {
		margin: 0;
		font-size: var(--text-body-md);
		line-height: 1.5;
		text-wrap: pretty;
	}

	.keycap {
		padding: 0.05rem 0.3rem;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-xs);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
	}

	.enter-key {
		padding: 0 5px;
		border: 1px solid color-mix(in srgb, var(--bg-color) 40%, transparent);
		border-radius: var(--radius-xs);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
	}

	.prompt-form {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-title-lg);
		text-align: center;
		color: var(--text-color);
	}

	.prompt-hint {
		margin: 0;
		text-align: center;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--sub-color);
	}

	.tap-actions {
		display: grid;
		grid-template-columns: repeat(2, 1fr);
		gap: 0.75rem;
	}

	.tap-button {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		font-family: var(--font-body);
		font-size: var(--text-body);
		border-radius: var(--radius-sm);
		padding: 0.9rem 1rem;
		cursor: pointer;
		text-align: center;
		border: 1px solid var(--sub-color);
		background: var(--bg-color);
		color: var(--text-color);
	}

	.tap-button kbd {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		line-height: 1;
		color: var(--sub-color);
		border: 1px solid currentColor;
		border-radius: var(--radius-xs);
		padding: 0.15rem 0.3rem;
	}

	.tap-button:disabled {
		cursor: default;
		opacity: 0.6;
	}

	.tap-button.know:hover:not(:disabled) {
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.tap-button.dont-know:hover:not(:disabled) {
		border-color: var(--error-color);
		color: var(--error-color);
	}

	/* What the item just answered turned out to be. A fake is revealed only here,
	   after the answer, so the trap still works while it is on screen. */
	.previous {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) auto;
		align-items: baseline;
		gap: 0.4rem 1rem;
		width: 100%;
		max-width: 39rem;
		box-sizing: border-box;
		padding: 0.75rem 1rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 32%, transparent);
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--sub-alt-color) 45%, var(--bg-color));
	}

	.previous-word {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0 0.6rem;
		min-width: 0;
	}

	.previous-form {
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-title-sm);
		color: var(--text-color);
	}

	.previous-form.fake {
		color: var(--sub-color);
		text-decoration: line-through;
	}

	.previous-tag {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.previous-tag.fake {
		color: var(--error-color);
	}

	.previous-definition {
		font-size: var(--text-body-md);
		color: color-mix(in srgb, var(--text-color) 72%, var(--bg-color));
	}

	.outcome {
		display: flex;
		align-items: center;
		gap: 0.35rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		white-space: nowrap;
	}

	.outcome-mark {
		width: 6px;
		height: 6px;
		border-radius: var(--radius-xs);
		background: currentColor;
	}

	.outcome.good {
		color: var(--label-number);
	}

	.outcome.learning {
		color: var(--tier-learning);
	}

	.outcome.bad {
		color: var(--error-color);
	}

	.error {
		margin: 0;
		text-align: center;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		color: var(--error-color);
	}

	.actions {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.75rem;
	}

	.actions.end {
		justify-content: flex-end;
	}

	.recap-card {
		text-align: center;
		align-items: center;
	}

	.recap-title {
		margin: 0;
		font-family: var(--font-display);
		font-size: var(--text-title-md);
		color: var(--text-color);
	}

	.recap-note {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		color: var(--sub-color);
	}

	.recap-range {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--sub-color);
	}

	.recap-stats {
		display: flex;
		gap: 1.75rem;
	}

	.stat {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.2rem;
	}

	.stat-value {
		font-family: var(--font-display);
		font-size: var(--text-title-md);
		color: var(--main-color);
	}

	.stat-label {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	/* Too narrow for the meter beside a 39rem card: drop it (and its toggle)
	   rather than squeeze the card. */
	@media (max-width: 62rem) {
		.layout {
			grid-template-columns: minmax(0, 1fr);
		}

		.centre {
			grid-column: 1;
			margin-inline: auto;
			width: 100%;
			max-width: 39rem;
		}

		.meter-col,
		.meter-toggle {
			display: none;
		}
	}

	@media (max-width: 40rem) {
		.previous {
			grid-template-columns: minmax(0, 1fr) auto;
		}
	}
</style>
