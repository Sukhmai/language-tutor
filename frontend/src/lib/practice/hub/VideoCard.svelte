<script lang="ts">
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import { passageColorVar } from '$lib/passageColor';
	import { formatClock } from '$lib/formatClock';
	import { youtubeThumbnail } from '$lib/youtubeId';
	import {
		actionExcerpt,
		formatPracticedAgo,
		videoBucket,
		videoStats,
		type LibraryVideo
	} from '$lib/practice/library';
	import ExcerptTrack from './ExcerptTrack.svelte';
	import ExcerptCells from './ExcerptCells.svelte';
	import StatusPill from './StatusPill.svelte';
	import VideoAction from './VideoAction.svelte';

	// One video on the hub's shelf. The whole card opens its next excerpt (or
	// recap); the call to action is the real, focusable control.
	let { video }: { video: LibraryVideo } = $props();

	const bucket = $derived(videoBucket(video));
	const stats = $derived(videoStats(video));
	const excerpt = $derived(actionExcerpt(video));
	const when = $derived(
		video.lastPracticedAt
			? formatPracticedAgo(video.lastPracticedAt, getLocale())
			: m.practiceHubAdded({ when: formatPracticedAgo(video.createdAt, getLocale()) })
	);
	const cta = $derived.by(() => {
		if (bucket === 'done') return m.practiceHubCardRecap();
		if (!excerpt) return '';
		return excerpt.state === 'active'
			? m.practiceHubCardResume({ n: excerpt.index })
			: m.practiceHubCardStart({ n: excerpt.index });
	});

	let action: VideoAction | undefined = $state();
	function onCardClick(event: MouseEvent) {
		if ((event.target as HTMLElement).closest('a, button')) return;
		action?.activate();
	}
</script>

<!-- The CTA inside is the keyboard control; the card click only widens its target. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="card" class:clickable={bucket !== 'processing'} onclick={bucket === 'processing' ? undefined : onCardClick}>
	<div class="thumb">
		{#if video.videoId}
			<img src={youtubeThumbnail(video.videoId)} alt="" loading="lazy" />
		{/if}
		<StatusPill {bucket} />
		{#if video.durationMillis > 0}
			<span class="duration">{formatClock(video.durationMillis)}</span>
		{/if}
		<ExcerptTrack excerpts={video.excerpts} durationMillis={video.durationMillis} height={7} />
	</div>
	<div class="body">
		<h3 class="title" class:complete={bucket === 'done'}>
			<i style={`background:var(${passageColorVar(video.textId)})`}></i>
			<span>{video.title || m.practiceHubUntitled()}</span>
		</h3>
		<p class="meta">{when}</p>
		<span class="spacer"></span>
		{#if bucket === 'processing'}
			<p class="processing">{m.practiceHubProcessingNote()}</p>
		{:else}
			<div class="foot">
				<div class="cells-row">
					<ExcerptCells excerpts={video.excerpts} />
					<span class="mobile-words">{m.practiceHubStatWords({ n: stats.words })}</span>
				</div>
				<p class="stat" class:complete={bucket === 'done'}>
					{m.practiceHubStatDone({ done: stats.done, total: stats.total })}{#if stats.avg !== null}
						· {m.practiceHubStatAvg({ avg: stats.avg.toFixed(1) })}{/if} · {m.practiceHubStatWords({ n: stats.words })}
				</p>
				{#if cta}
					<VideoAction bind:this={action} {video} class={`cta${bucket === 'done' ? ' complete' : ''}`}>{cta}</VideoAction>
				{/if}
			</div>
		{/if}
	</div>
</div>

<style>
	.card {
		display: flex;
		flex-direction: column;
		min-width: 0;
		overflow: hidden;
		border: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		transition: border-color 150ms ease;
	}

	.card.clickable {
		cursor: pointer;
	}

	.card.clickable:hover {
		border-color: color-mix(in srgb, var(--main-color) 55%, var(--sub-color));
	}

	.card.clickable:hover :global(.cta) {
		text-decoration: underline;
		text-underline-offset: 3px;
	}

	.thumb {
		--track-later: color-mix(in srgb, var(--bg-color) 80%, transparent);
		position: relative;
		aspect-ratio: 16 / 9;
		background: color-mix(in srgb, var(--sub-color) 20%, var(--bg-color));
	}

	.thumb img {
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
	}

	.duration {
		position: absolute;
		right: 10px;
		bottom: 16px;
		padding: 2px 6px;
		border-radius: var(--radius-xs);
		background: var(--text-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
	}

	.body {
		display: flex;
		flex: 1;
		flex-direction: column;
		gap: 12px;
		padding: 12px 14px 14px;
	}

	.title {
		display: flex;
		align-items: baseline;
		gap: 9px;
		margin: 0;
		font-family: var(--font-display);
		font-size: var(--text-body);
		font-weight: 400;
		line-height: 1.25;
		text-wrap: pretty;
		color: var(--text-color);
	}

	.title.complete {
		color: var(--success-color);
	}

	.title i {
		flex: none;
		width: 9px;
		height: 9px;
		border-radius: var(--radius-xs);
	}

	.meta {
		margin: -6px 0 0 18px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.spacer {
		flex: 1;
	}

	.processing {
		margin: 0;
		font-family: var(--font-body);
		font-style: italic;
		font-size: var(--text-body-md);
		color: var(--sub-color);
	}

	.foot {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	.cells-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
	}

	.mobile-words {
		display: none;
		flex: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--success-color);
	}

	.stat {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.stat.complete {
		color: var(--success-color);
	}

	.foot :global(.cta) {
		align-self: flex-start;
		padding: 0;
		border: 0;
		background: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		text-decoration: none;
		color: var(--main-color);
		cursor: pointer;
	}

	.foot :global(.cta.complete) {
		color: var(--success-color);
	}

	.foot :global(.cta:hover),
	.foot :global(.cta:focus-visible) {
		text-decoration: underline;
		text-underline-offset: 3px;
	}

	/* Mobile: title 16px; the footer is cells plus ↑words. */
	@media (max-width: 1023px) {
		.title {
			font-size: var(--text-body);
		}

		.mobile-words {
			display: inline;
		}

		.stat,
		.foot :global(.cta) {
			display: none;
		}
	}
</style>
