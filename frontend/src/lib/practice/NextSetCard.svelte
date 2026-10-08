<script lang="ts">
	import { deserialize } from '$app/forms';
	import { invalidate } from '$app/navigation';
	import { m } from '$lib/paraglide/messages.js';
	import { BeginNextSet } from '$lib/practice/beginNextSet.svelte';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import Button from '$lib/ui/Button.svelte';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';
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
	const beginNextSet = new BeginNextSet();
	let abandonInFlight = $state(false);
	const inFlight = $derived(beginNextSet.inFlight || abandonInFlight);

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

	async function abandon() {
		if (inFlight) return;
		abandonInFlight = true;
		try {
			const res = await fetch('/practice?/abandon', { method: 'POST', body: new FormData() });
			deserialize(await res.text());
			await invalidate('app:practiceSets');
			await invalidate('app:dueCount');
		} finally {
			abandonInFlight = false;
		}
	}
</script>

<section class="next-set" class:resume={isResume}>
	{#if isResume}
		<div class="header">
			<div class="lede">
				<Eyebrow tone="main">{m.practiceSetInProgressEyebrow({ n: setNumber })}</Eyebrow>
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
			<Button waiting={inFlight} onclick={beginNextSet.begin}>
				{m.practiceResumeSet({
					answered: active?.answeredCount ?? 0,
					total: active?.totalItems ?? 0
				})}
			</Button>
			<Button variant="secondary" disabled={inFlight} onclick={abandon}>
				{m.practiceAbandonSet()}
			</Button>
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
			<Button waiting={inFlight} onclick={beginNextSet.begin}>{m.practiceBeginSetPlain()}</Button>
		</div>
	{:else}
		<div class="actions centered">
			<Button waiting={inFlight} onclick={beginNextSet.begin}>{m.practiceBeginSetPlain()}</Button>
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
		font-size: var(--text-title-lg);
		font-weight: 400;
		line-height: 1.15;
		letter-spacing: var(--tracking-display);
		color: var(--text-color);
	}

	.lede {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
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
		font-size: var(--text-title-lg);
		line-height: 1;
		color: var(--text-color);
	}

	.stat .label {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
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

	@media (max-width: 700px) {
		.next-set {
			padding: 1.125rem;
		}

		.passage {
			font-size: var(--text-title-md);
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

		.actions :global(.btn) {
			width: 100%;
			min-height: var(--control-h-touch);
		}
	}
</style>
