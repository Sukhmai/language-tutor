<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';

	// One segment per card, grouped 2 / (up to 4) / rest by section, with a
	// larger gap between groups -- the shape that makes each set read as an
	// individual object without a label. Shared by the runner header, the
	// next-set card, the rail rows and the recap header.
	export type ArcItem = {
		section: string; // 'warmup' | 'focus' | 'production' | 'transfer'
		completed?: boolean;
		outcome?: string; // '' | 'correct' | 'wrong'
	};

	type Size = 'rail' | 'nextSet' | 'recap' | 'runner' | 'chain';
	type Variant = 'live' | 'historical' | 'preview' | 'empty';

	let {
		items,
		size = 'nextSet',
		variant = 'historical',
		current = -1,
		emphasizeCurrent = false
	}: {
		items: ArcItem[];
		size?: Size;
		variant?: Variant;
		// Index of the in-progress segment for a live arc; -1 for none.
		current?: number;
		// Runner only: widen + light the current segment (the one glow in the
		// design). Off for the resume card, where `current` just marks the
		// next-up segment.
		emphasizeCurrent?: boolean;
	} = $props();

	const SIZES: Record<Size, { h: string; gap: string; group: string }> = {
		rail: { h: '3px', gap: '1.5px', group: '5px' },
		nextSet: { h: '6px', gap: '4px', group: '1.5rem' },
		recap: { h: '4px', gap: '2px', group: '8px' },
		runner: { h: '2px', gap: '3px', group: '18px' },
		chain: { h: '10px', gap: '3px', group: '6px' }
	};
	const dims = $derived(SIZES[size]);

	function segColor(it: ArcItem, flat: number): string {
		if (variant === 'empty') {
			// The dashed "next set" slot -- no per-section highlighting, every
			// segment reads as pending.
			return 'color-mix(in srgb, var(--sub-color) 30%, var(--bg-color))';
		}
		if (variant === 'preview') {
			return it.section === 'focus'
				? 'var(--main-color)'
				: 'color-mix(in srgb, var(--sub-color) 55%, transparent)';
		}
		if (variant === 'live' && flat === current) return 'var(--main-color)';
		// Correct == --success-color (green), wrong == --error-color (red),
		// matching the recap manifest's lemma colours. Not --main-color for
		// correct: in warm-accent themes it collides with --error-color, so
		// correct and wrong segments become one smudge.
		if (it.outcome === 'correct') {
			return variant === 'historical'
				? 'color-mix(in srgb, var(--success-color) 45%, transparent)'
				: 'var(--success-color)';
		}
		if (it.outcome === 'wrong') {
			return variant === 'historical'
				? 'color-mix(in srgb, var(--error-color) 55%, transparent)'
				: 'var(--error-color)';
		}
		if (it.completed) return 'color-mix(in srgb, var(--main-color) 55%, var(--rule))';
		return 'var(--rule)';
	}

	// warm-up | focus (+ production) | transfer. Each group's flex is its own
	// segment count, so segments stay equal width whatever the session size
	// (the design's 8-card 2/4/2 mock, or a real 2/5/3 ten-card set) and the
	// inter-group gap carries the three-movement shape.
	const groups = $derived.by(() => {
		// Each entry keeps its index in `items` (data-seg), so a caller can
		// find the segment for an item even when sections are interleaved.
		type Entry = { it: ArcItem; index: number };
		const buckets: { warmup: Entry[]; focus: Entry[]; transfer: Entry[] } = {
			warmup: [],
			focus: [],
			transfer: []
		};
		items.forEach((it, index) => {
			if (it.section === 'warmup') buckets.warmup.push({ it, index });
			else if (it.section === 'focus' || it.section === 'production') buckets.focus.push({ it, index });
			else buckets.transfer.push({ it, index });
		});
		let flat = 0;
		const out: {
			key: string;
			flex: number;
			segs: { color: string; flat: number; index: number; emph: boolean }[];
		}[] = [];
		for (const key of ['warmup', 'focus', 'transfer'] as const) {
			const bucket = buckets[key];
			if (bucket.length === 0) continue;
			out.push({
				key,
				flex: bucket.length,
				segs: bucket.map(({ it, index }) => {
					const seg = {
						color: segColor(it, flat),
						flat,
						index,
						emph: emphasizeCurrent && variant === 'live' && flat === current
					};
					flat += 1;
					return seg;
				})
			});
		}
		return out;
	});

	const answered = $derived(items.filter((it) => it.completed).length);
	const correct = $derived(items.filter((it) => it.outcome === 'correct').length);
	const missed = $derived(items.filter((it) => it.outcome === 'wrong').length);
</script>

<div
	class="arc"
	style={`--seg-h:${dims.h};--seg-gap:${dims.gap};--group-gap:${dims.group}`}
	role={variant === 'live' ? 'progressbar' : 'img'}
	aria-valuenow={variant === 'live' ? answered : undefined}
	aria-valuemax={variant === 'live' ? items.length : undefined}
	aria-label={variant === 'live'
		? m.practiceProgressLabel({ current: answered, total: items.length })
		: m.practiceArcSummary({ total: items.length, correct, missed })}
>
	{#each groups as group (group.key)}
		<span class="group" style={`flex:${group.flex}`}>
			{#each group.segs as seg (seg.flat)}
				<span
					class="seg"
					data-seg={seg.index}
					class:emph={seg.emph}
					style={seg.emph ? undefined : `background:${seg.color}`}
				></span>
			{/each}
		</span>
	{/each}
</div>

<style>
	.arc {
		display: flex;
		align-items: center;
		gap: var(--group-gap);
		min-width: 0;
		flex: 1 1 auto;
	}

	.group {
		display: flex;
		gap: var(--seg-gap);
		min-width: 0;
	}

	.seg {
		flex: 1;
		height: var(--seg-h);
		min-width: 0;
		border-radius: var(--radius-xs);
		transition: flex 220ms ease;
	}

	.seg.emph {
		flex: 2.4;
		background: var(--main-color);
		box-shadow: 0 0 8px color-mix(in srgb, var(--main-color) 80%, transparent);
	}
</style>
