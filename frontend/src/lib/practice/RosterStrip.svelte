<script lang="ts">
	import type { RosterWord } from '$lib/gen/practice/v1/practice_pb';

	// An adaptive video set's progress: one group per roster word, one
	// segment per rung it climbs from where it started. Segments fill as the
	// word climbs (and empty again when a miss drops it); a learned word is
	// all green, an unfinished one keeps its gap in red. The runner header's
	// counterpart to SessionArc, whose fixed item count an adaptive set
	// doesn't have.

	let { roster, current = '' }: { roster: RosterWord[]; current?: string } = $props();

	const GLOW = '0 0 8px color-mix(in srgb, var(--main-color) 80%, transparent)';

	const groups = $derived(
		roster.map((word) => {
			const steps = Math.max(1, word.ladder.length - word.startRung);
			const filled =
				word.status === 'learned' ? steps : Math.min(steps, Math.max(0, word.rung - word.startRung));
			return {
				word,
				steps,
				segs: Array.from({ length: steps }, (_, i) => {
					if (i < filled) return word.status === 'learned' ? 'learned' : 'climbed';
					return word.status === 'unfinished' ? 'unfinished' : 'todo';
				})
			};
		})
	);
</script>

<div class="strip" role="img" aria-label={roster.map((w) => `${w.lemma}: ${w.status}`).join(', ')}>
	{#each groups as group (group.word.userWordId)}
		<span
			class="group"
			class:current={group.word.userWordId === current}
			style={`flex: ${group.steps}; ${group.word.userWordId === current ? `--glow: ${GLOW}` : ''}`}
			data-word={group.word.userWordId}
			title={group.word.lemma}
		>
			{#each group.segs as seg, i (i)}
				<span class={`seg ${seg}`}></span>
			{/each}
		</span>
	{/each}
</div>

<style>
	.strip {
		display: flex;
		align-items: center;
		gap: 14px;
		min-width: 0;
		flex: 1 1 auto;
	}

	.group {
		display: flex;
		gap: 3px;
		min-width: 0;
		transform-origin: center;
	}

	.seg {
		flex: 1;
		height: 3px;
		min-width: 0;
		border-radius: 1px;
		background: var(--rule);
		transition: background 220ms ease;
	}

	.group.current .seg {
		height: 4px;
	}

	.group.current .seg.todo {
		background: color-mix(in srgb, var(--main-color) 45%, var(--rule));
		box-shadow: var(--glow);
	}

	/* Correct == --label-number, as SessionArc: --main-color collides with
	   --error-color in warm-accent themes. */
	.seg.climbed {
		background: color-mix(in srgb, var(--label-number) 55%, var(--rule));
	}

	.seg.learned {
		background: var(--label-number);
	}

	.seg.unfinished {
		background: color-mix(in srgb, var(--error-color) 55%, transparent);
	}
</style>
