<script lang="ts">
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import NextSetCard from '$lib/practice/NextSetCard.svelte';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import StrengthChip from '$lib/StrengthChip.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	const recap = $derived(data.recap);
	const words = $derived(recap?.words ?? []);

	// A set with no completed_at is still being answered. The recap manifest and
	// reviewed sentences would spoil the remaining prompts, so hold them back and
	// reuse the hub's resume card (NextSetCard) instead.
	const inProgress = $derived(!!recap?.found && !recap.completedAt);

	// The rhythm (from the practice layout load) counts every session created
	// today, the in-progress one included, so its last row's setCount is this
	// active set's place in today's log -- matching the hub's resume label.
	const setsToday = $derived(data.rhythm?.days?.at(-1)?.setCount ?? 0);

	const arcItems = $derived<ArcItem[]>(
		words.map((w) => ({
			section: w.section,
			completed: true,
			outcome: w.outcome === 'wrong' ? 'wrong' : 'correct'
		}))
	);

	const relativeFormatter = $derived(new Intl.RelativeTimeFormat(getLocale(), { numeric: 'always' }));
	const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
		['day', 86400000],
		['hour', 3600000],
		['minute', 60000]
	];
	function relative(rfc3339: string): string {
		const t = new Date(rfc3339).getTime();
		if (!Number.isFinite(t)) return '';
		const delta = t - Date.now();
		for (const [unit, ms] of UNITS) {
			if (Math.abs(delta) >= ms) return relativeFormatter.format(Math.round(delta / ms), unit);
		}
		return relativeFormatter.format(Math.round(delta / 60000), 'minute');
	}

	function durationLabel(seconds: number): string {
		if (seconds <= 0) return '';
		const m = Math.floor(seconds / 60);
		const s = seconds % 60;
		return m > 0 ? `${m}m ${s}s` : `${s}s`;
	}

	const strengthRank: Record<string, number> = {
		new: 0,
		learning: 1,
		familiar: 2,
		strong: 3,
		known: 4
	};

	function arrow(w: { strengthFrom: string; strengthTo: string }): string {
		const from = strengthRank[w.strengthFrom] ?? 0;
		const to = strengthRank[w.strengthTo] ?? 0;
		if (to > from) return '↑';
		if (to < from) return '↓';
		return '·';
	}

	// Split the saved sentence around the target word. Offsets are rune
	// offsets into example_sentence (see word_contexts), so iterate by code
	// point rather than by UTF-16 unit.
	function sentenceParts(w: {
		exampleSentence: string;
		exampleSentenceStart: number;
		exampleSentenceEnd: number;
	}): { before: string; target: string; after: string } {
		const chars = [...w.exampleSentence];
		const { exampleSentenceStart: start, exampleSentenceEnd: end } = w;
		if (end <= start || start < 0 || end > chars.length) {
			return { before: w.exampleSentence, target: '', after: '' };
		}
		return {
			before: chars.slice(0, start).join(''),
			target: chars.slice(start, end).join(''),
			after: chars.slice(end).join('')
		};
	}
</script>

<main class="recap">
	{#if !recap?.found}
		<p class="missing">{m.practiceRecapMissing()}</p>
	{:else if inProgress}
		<NextSetCard active={data.activeSession} preview={undefined} setNumber={setsToday} />
	{:else}
		<section class="head">
			<div class="head-top">
				<div class="titles">
					<p class="eyebrow">
						{m.practiceRecapEyebrow()}
						{#if recap.durationSeconds > 0}
							· {durationLabel(recap.durationSeconds)}
						{/if}
					</p>
				</div>
				<div class="head-arc">
					<SessionArc items={arcItems} size="recap" variant="historical" />
				</div>
			</div>

			<div class="manifest">
				{#each words as w (w.userWordId + w.lemma)}
					<div class="row" class:wrong={w.outcome === 'wrong'}>
						<span
							class="lemma"
							class:right={w.outcome !== 'wrong'}
							class:missed={w.outcome === 'wrong'}
						>
							{w.lemma}
						</span>
						<span class="source">{w.sourceTitle}</span>
						<span class="transition">
							<StrengthChip status={w.strengthFrom} />
							<span class="arrow" class:down={arrow(w) === '↓'}>{arrow(w)}</span>
							<StrengthChip status={w.strengthTo} />
						</span>
						<span class="next" class:soon={w.outcome === 'wrong'}>
							{#if w.nextReviewAt === ''}
								{m.vocabNotScheduledLabel()}
							{:else}
								{relative(w.nextReviewAt)}
							{/if}
						</span>
					</div>
				{/each}
			</div>

		</section>

		{#if words.length > 0}
			<section class="reviewed" aria-label={m.vocabLabel()}>
				<p class="section-eyebrow">{m.practiceRecapReviewedHeading()}</p>
				<ul class="sentences">
					{#each words as w (w.userWordId + w.lemma)}
						{@const parts = sentenceParts(w)}
						<li>
							<a
								class="sentence-row"
								class:wrong={w.outcome === 'wrong'}
								href={`/vocab/${encodeURIComponent(w.userWordId)}`}
							>
								{#if parts.target !== ''}
									<span class="sentence"
										>{parts.before}<span class="target">{parts.target}</span>{parts.after}</span
									>
								{:else if w.exampleSentence !== ''}
									<span class="sentence">{w.exampleSentence}</span>
								{:else}
									<span class="sentence"><span class="target">{w.lemma}</span></span>
								{/if}
							</a>
						</li>
					{/each}
				</ul>
			</section>
		{/if}
	{/if}
</main>

<style>
	.recap {
		--dim: color-mix(in srgb, var(--sub-color) 35%, var(--text-color));
		--rule: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 2.25rem;
		max-width: 58rem;
		margin: 0 auto;
		padding: 2.75rem 2.25rem 3rem;
		background: var(--bg-color);
	}

	.head {
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
		padding: 1.75rem 1.875rem;
		border: 1px solid var(--main-color);
		background: color-mix(in srgb, var(--sub-alt-color) 42%, var(--bg-color));
	}

	.head-top {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1.5rem;
	}

	.titles {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
	}

	.eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--main-color);
	}

	.head-arc {
		flex: 0 0 168px;
		display: flex;
		align-items: center;
		padding-top: 0.5rem;
	}

	.manifest {
		display: flex;
		flex-direction: column;
	}

	.row {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 0.5625rem 0;
		border-bottom: 1px solid var(--rule);
	}

	.lemma {
		width: 8.5rem;
		flex: 0 0 auto;
		font-family: var(--font-display);
		font-size: 1rem;
		color: var(--text-color);
	}

	.lemma.right {
		color: var(--main-color);
	}

	.lemma.missed {
		color: var(--error-color);
	}

	.source {
		flex: 1;
		min-width: 0;
		font-family: var(--font-body);
		font-size: 0.8125rem;
		color: var(--sub-color);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.transition {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		width: 12.5rem;
		flex: 0 0 auto;
	}

	.arrow {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		color: var(--dim);
	}

	.arrow.down {
		color: var(--error-color);
	}

	.next {
		width: 5.5rem;
		flex: 0 0 auto;
		text-align: right;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.next.soon {
		color: var(--error-color);
	}

	.reviewed {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.section-eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.sentences {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
	}

	.sentence-row {
		display: block;
		padding: 0.6875rem 0;
		border-bottom: 1px solid var(--rule);
		text-decoration: none;
	}

	.sentences li:last-child .sentence-row {
		border-bottom: none;
	}

	.sentence {
		font-family: var(--font-body);
		font-size: 1.0625rem;
		line-height: 1.7;
		color: var(--text-color);
		text-wrap: pretty;
	}

	.target {
		font-weight: 600;
		color: var(--main-color);
	}

	.sentence-row.wrong .target {
		color: var(--error-color);
	}

	.sentence-row:hover .target {
		text-decoration: underline;
		text-underline-offset: 2px;
	}

	.missing {
		font-family: var(--font-display);
		font-style: italic;
		color: var(--sub-color);
	}

	@media (max-width: 700px) {
		.recap {
			gap: 1.5rem;
			padding: 1.25rem 1rem calc(120px + env(safe-area-inset-bottom, 0));
		}

		.head {
			padding: 1.125rem;
		}

		.head-top {
			flex-direction: column;
			gap: 0.75rem;
		}

		.head-arc {
			flex-basis: auto;
			width: 100%;
			padding-top: 0;
		}

		.row {
			flex-wrap: wrap;
			gap: 0.375rem 1rem;
		}

		.source {
			order: 3;
			flex-basis: 100%;
		}
	}
</style>
