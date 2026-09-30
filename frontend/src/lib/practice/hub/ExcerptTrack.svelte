<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import { SET_SIZE, type LibraryExcerpt } from '$lib/practice/library';

	// The strip along a video thumbnail's bottom edge: one segment per excerpt
	// at its place in the video, filled by state.
	let {
		excerpts,
		durationMillis,
		height = 8
	}: { excerpts: LibraryExcerpt[]; durationMillis: number; height?: number } = $props();

	const timed = $derived(durationMillis > 0 ? excerpts.filter((e) => e.hasAudio) : []);
	const done = $derived(excerpts.filter((e) => e.state === 'done').length);

	function fill(e: LibraryExcerpt): string {
		switch (e.state) {
			case 'done':
				return 'var(--main-color)';
			case 'active': {
				const pct = Math.round(((e.answered ?? 0) / SET_SIZE) * 100);
				return `linear-gradient(to right, var(--main-color) ${pct}%, color-mix(in srgb, var(--main-color) 22%, var(--bg-color)) ${pct}%)`;
			}
			case 'next':
				return 'repeating-linear-gradient(135deg, var(--main-color) 0 2px, transparent 2px 5px)';
			default:
				return 'var(--track-later)';
		}
	}
</script>

{#if timed.length}
	<div
		class="track"
		style={`height:${height}px`}
		role="img"
		aria-label={m.practiceHubTrackLabel({ done, total: excerpts.length })}
	>
		{#each timed as e (e.tokenStart)}
			<i
				style={`left:${(e.startMillis / durationMillis) * 100}%; width:${((e.endMillis - e.startMillis) / durationMillis) * 100}%; background:${fill(e)}`}
			></i>
		{/each}
	</div>
{/if}

<style>
	.track {
		position: absolute;
		right: 0;
		bottom: 0;
		left: 0;
		background: color-mix(in srgb, var(--text-color) 14%, transparent);
	}

	i {
		position: absolute;
		top: 0;
		bottom: 0;
	}
</style>
