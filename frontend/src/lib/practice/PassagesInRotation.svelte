<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import type { GetPracticePassagesResponse } from '$lib/gen/vocab/v1/vocab_pb';

	let { passages }: { passages: GetPracticePassagesResponse | undefined } = $props();

	const rows = $derived(passages?.passages ?? []);
</script>

{#if rows.length > 0}
	<section class="passages">
		<p class="section-eyebrow">{m.practicePassagesTitle()}</p>
		<div class="rows">
			{#each rows as p (p.textId)}
				<div class="row">
					<a class="title" href={`/?id=${p.textId}`}>{p.title || m.practicePassageUntitled()}</a>
					<span class="sets">{m.practicePassageSetsTouched({ count: p.setsTouched })}</span>
					<span class="due">
						{#if p.wordsDue > 0}
							{m.practicePassageWordsDue({ count: p.wordsDue })}
						{:else}
							<span class="saved">{m.practicePassageWordsSaved({ count: p.wordsSaved })}</span>
						{/if}
					</span>
				</div>
			{/each}
		</div>
	</section>
{/if}

<style>
	.passages {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.section-eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.rows {
		display: flex;
		flex-direction: column;
	}

	.row {
		display: flex;
		align-items: center;
		gap: 1.25rem;
		padding: 0.875rem 0;
		border-bottom: 1px solid var(--rule);
	}

	.title {
		flex: 1;
		min-width: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 1.0625rem;
		color: var(--text-color);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.sets {
		width: 4.5rem;
		text-align: right;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		color: var(--dim);
	}

	.due {
		width: 5.5rem;
		text-align: right;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--tier-learning);
	}

	.due .saved {
		color: var(--sub-color);
	}

	@media (max-width: 700px) {
		/* Title gets the full row width (keeps its ellipsis); sets/due flow
		   left-aligned onto a second line instead of squeezing the title. */
		.row {
			flex-wrap: wrap;
			align-items: baseline;
			gap: 0.35rem 1rem;
			padding: 0.75rem 0;
		}

		.title {
			flex-basis: 100%;
		}

		.sets,
		.due {
			width: auto;
			text-align: left;
		}
	}
</style>
