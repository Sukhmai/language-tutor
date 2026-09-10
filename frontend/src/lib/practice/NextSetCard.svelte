<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { deserialize } from '$app/forms';
	import { invalidate } from '$app/navigation';
	import { m } from '$lib/paraglide/messages.js';
	import { rememberReturnTo } from '$lib/returnTo';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import type {
		GetActivePracticeSessionResponse,
		PreviewPracticeSessionResponse
	} from '$lib/gen/vocab/v1/vocab_pb';

	let {
		preview,
		active,
		setNumber = 1
	}: {
		preview: PreviewPracticeSessionResponse | undefined;
		active: GetActivePracticeSessionResponse | undefined;
		// The set's place in today's log, for the eyebrow / button label.
		setNumber?: number;
	} = $props();

	const isResume = $derived(!!active?.active);
	let inFlight = $state(false);

	// Set number shown in the eyebrow: for a resume it is the active roster's
	// place; otherwise the next one, i.e. one past whatever the log holds. The
	// hub passes neither a running count here, so we label generically when we
	// cannot be certain -- "ready" / "in progress" carry the state.
	const wordCount = $derived(
		isResume ? (active?.totalItems ?? 0) : (preview?.total ?? 0)
	);

	const previewItems = $derived<ArcItem[]>(
		(preview?.items ?? []).map((i) => ({ section: i.section }))
	);
	const resumeItems = $derived<ArcItem[]>(
		(active?.items ?? []).map((i) => ({ section: i.section, completed: i.completed }))
	);

	// The source passage the set revisits -- shown as the card's headline in
	// both the ready and resume states. Falls back to a generic label for a
	// mixed set with no single anchor.
	const anchorLabel = $derived.by(() => {
		const title = isResume ? active?.anchorTitle : preview?.anchorTitle;
		return title && title !== '' ? title : m.practiceArcFocusGeneric();
	});

	function begin() {
		if (inFlight) return;
		inFlight = true;
		rememberReturnTo('/practice');
		void goto('/practice/session');
	}

	async function abandon() {
		if (inFlight) return;
		inFlight = true;
		try {
			const res = await fetch('/practice?/abandon', { method: 'POST', body: new FormData() });
			deserialize(await res.text());
			await invalidate('app:practiceSets');
			await invalidate('app:dueCount');
		} finally {
			inFlight = false;
		}
	}
</script>

<section class="next-set" class:resume={isResume}>
	{#if isResume}
		<div class="header">
			<div class="lede">
				<p class="eyebrow">{m.practiceSetInProgressEyebrow({ n: setNumber })}</p>
				<h2 class="passage">{anchorLabel}</h2>
			</div>
		</div>

		<div class="arc-hero">
			<SessionArc
				items={resumeItems}
				size="nextSet"
				variant="live"
				current={active?.answeredCount ?? 0}
			/>
		</div>

		<div class="actions">
			<button type="button" class="primary" aria-busy={inFlight} onclick={begin}>
				{m.practiceResumeSet({
					answered: active?.answeredCount ?? 0,
					total: active?.totalItems ?? 0
				})}
			</button>
			<button type="button" class="ghost" aria-busy={inFlight} onclick={abandon}>
				{m.practiceAbandonSet()}
			</button>
		</div>
	{:else if preview}
		<div class="top">
			<h2 class="passage">{anchorLabel}</h2>
			<div class="stats">
				<span class="stat">
					<span class="value">{preview.passageCount}</span>
					<span class="label">{m.practiceStatPassages()}</span>
				</span>
				<span class="stat">
					<span class="value">{preview.firstSeenCount}</span>
					<span class="label">{m.practiceStatFirstSeen()}</span>
				</span>
				<span class="stat">
					<span class="value">~{Math.max(1, Math.round(wordCount / 2))}</span>
					<span class="label">{m.practiceStatMinutes()}</span>
				</span>
			</div>
		</div>

		<div class="arc-hero">
			<SessionArc items={previewItems} size="nextSet" variant="preview" />
		</div>

		<div class="actions centered">
			<button type="button" class="primary" aria-busy={inFlight} onclick={begin}>
				{m.practiceBeginSetPlain()}
			</button>
		</div>
	{:else}
		<div class="actions centered">
			<button type="button" class="primary" aria-busy={inFlight} onclick={begin}>
				{m.practiceBeginSetPlain()}
			</button>
		</div>
	{/if}
</section>

<style>
	.next-set {
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
		padding: 1.875rem 1.75rem;
		border: 1px solid var(--main-color);
		background: color-mix(in srgb, var(--main-color) 5%, transparent);
	}

	.header {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1.25rem;
	}

	/* Ready state: source passage as the headline, stats vertically centred
	   against it in the top-right. */
	.top {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1.75rem;
	}

	.passage {
		margin: 0;
		min-width: 0;
		font-family: var(--font-display);
		font-size: clamp(1.375rem, 2.5vw, 1.75rem);
		font-weight: 400;
		line-height: 1.15;
		letter-spacing: -0.025em;
		color: var(--text-color);
	}

	.lede {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
	}

	.eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--main-color);
	}

	.stats {
		display: flex;
		flex: none;
		gap: 1.75rem;
		text-align: center;
	}

	.stat {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.stat .value {
		font-family: var(--font-display);
		font-size: 1.75rem;
		line-height: 1;
		color: var(--text-color);
	}

	.stat .label {
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.arc-hero {
		padding: 0.5rem 0;
	}

	.actions {
		display: flex;
		align-items: center;
		gap: 0.75rem;
	}

	.actions.centered {
		justify-content: center;
	}

	.primary,
	.ghost {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		border-radius: 4px;
		cursor: pointer;
	}

	.primary {
		padding: 0.625rem 1.5rem;
		color: var(--bg-color);
		background: var(--main-color);
		border: 1px solid var(--main-color);
	}

	.primary:hover {
		background: color-mix(in srgb, var(--main-color) 92%, var(--text-color));
	}

	.ghost {
		padding: 0.625rem 1.125rem;
		color: var(--sub-color);
		background: none;
		border: 1px solid color-mix(in srgb, var(--sub-color) 45%, transparent);
	}

	.ghost:hover {
		border-color: var(--sub-color);
	}

	[aria-busy='true'] {
		opacity: 0.7;
		pointer-events: none;
	}

	@media (max-width: 700px) {
		.next-set {
			padding: 1.125rem;
		}

		.passage {
			font-size: 1.375rem;
		}

		/* Restack rather than hide: after the other hub widgets drop below the
		   fold on mobile, these set-size / difficulty numbers appear nowhere
		   else. Title above, stats keep their horizontal 3-up row. */
		.top {
			flex-direction: column;
			align-items: flex-start;
			gap: 1.1rem;
		}

		.stats {
			gap: 1.5rem;
		}

		.actions {
			flex-direction: column;
			align-items: stretch;
		}

		.primary,
		.ghost {
			width: 100%;
			min-height: 44px;
		}
	}
</style>
