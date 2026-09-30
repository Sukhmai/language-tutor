<script lang="ts">
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import { passageColorVar } from '$lib/passageColor';
	import { formatClock, formatClockRange } from '$lib/formatClock';
	import { youtubeThumbnail } from '$lib/youtubeId';
	import {
		actionExcerpt,
		formatPracticedAgo,
		videoStats,
		type LibraryVideo
	} from '$lib/practice/library';
	import ExcerptTrack from './ExcerptTrack.svelte';
	import ExcerptCells from './ExcerptCells.svelte';
	import StatusPill from './StatusPill.svelte';
	import VideoAction from './VideoAction.svelte';

	// The hub's featured video: the unfinished (else next) excerpt to pick up,
	// quoted from its first line, with the whole video's excerpt scores.
	let { video }: { video: LibraryVideo } = $props();

	const excerpt = $derived(actionExcerpt(video));
	const stats = $derived(videoStats(video));
	const resuming = $derived(excerpt?.state === 'active');
	const range = $derived(
		excerpt ? (excerpt.hasAudio ? formatClockRange(excerpt.startMillis, excerpt.endMillis) : m.excerptTextOnly()) : ''
	);
	const meta = $derived(
		[
			video.lastPracticedAt
				? formatPracticedAgo(video.lastPracticedAt, getLocale())
				: m.practiceHubAdded({ when: formatPracticedAgo(video.createdAt, getLocale()) }),
			m.practiceHubStatWords({ n: stats.words })
		].join(' · ')
	);
</script>

{#if excerpt}
	<section class="continue" aria-label={m.practiceHubContinue()}>
		<div class="thumb">
			{#if video.videoId}
				<img src={youtubeThumbnail(video.videoId)} alt="" />
			{/if}
			<StatusPill bucket="continue" />
			{#if video.durationMillis > 0}
				<span class="duration">{formatClock(video.durationMillis)}</span>
			{/if}
			<ExcerptTrack excerpts={video.excerpts} durationMillis={video.durationMillis} height={8} />
		</div>
		<div class="detail">
			<div class="head">
				<h2 class="title">
					<i style={`background:var(${passageColorVar(video.textId)})`}></i>
					<a href={`/thread/${video.threadId}`}>{video.title || m.practiceHubUntitled()}</a>
				</h2>
				<p class="meta">{meta}</p>
			</div>
			<div class="next-line">
				<span class="next-label">
					{resuming
						? m.practiceHubResumeLabel({ n: excerpt.index, range })
						: m.practiceHubNextLabel({ n: excerpt.index, range })}
				</span>
				{#if excerpt.firstLine}
					<q>{excerpt.firstLine}</q>
				{/if}
			</div>
			<ExcerptCells excerpts={video.excerpts} layout="grid" />
			<span class="spacer"></span>
			<div class="foot">
				<span class="stat">
					{m.practiceHubStatDone({ done: stats.done, total: stats.total })}{#if stats.avg !== null}
						· {m.practiceHubStatAvg({ avg: stats.avg.toFixed(1) })}{/if} · {m.practiceHubStatWords({ n: stats.words })}
				</span>
				<VideoAction {video} class="primary">
					▶ {resuming
						? m.practiceHubResumeButton({ n: excerpt.index })
						: m.practiceHubStartButton({ n: excerpt.index })}
				</VideoAction>
			</div>
		</div>
	</section>
{/if}

<style>
	.continue {
		display: grid;
		grid-template-columns: minmax(0, 1.05fr) minmax(0, 1fr);
		overflow: hidden;
		border: 1px solid var(--main-color);
		border-radius: 6px;
		background: var(--bg-color);
	}

	.thumb {
		--pill-offset: 12px;
		--track-later: color-mix(in srgb, var(--sub-color) 28%, var(--bg-color));
		position: relative;
		min-height: 250px;
		background: color-mix(in srgb, var(--sub-color) 20%, var(--bg-color));
	}

	.thumb img {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		object-fit: cover;
	}

	.duration {
		position: absolute;
		right: 12px;
		bottom: 18px;
		padding: 2px 6px;
		border-radius: 3px;
		background: var(--text-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: 0.625rem;
	}

	.detail {
		display: flex;
		flex-direction: column;
		gap: 14px;
		min-width: 0;
		padding: 18px 20px;
	}

	.head {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}

	.title {
		display: flex;
		align-items: baseline;
		gap: 10px;
		margin: 0;
		font-family: var(--font-display);
		font-size: 1.375rem;
		font-weight: 400;
		line-height: 1.2;
		text-wrap: pretty;
	}

	.title i {
		flex: none;
		width: 10px;
		height: 10px;
		border-radius: 2px;
	}

	.title a {
		color: var(--text-color);
		text-decoration: none;
	}

	.title a:hover {
		text-decoration: underline;
		text-underline-offset: 3px;
	}

	.meta {
		margin: 0 0 0 20px;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		color: var(--sub-color);
	}

	.next-line {
		display: flex;
		flex-direction: column;
		gap: 6px;
		padding: 10px 12px;
		border-radius: 4px;
		background: color-mix(in srgb, var(--sub-color) 10%, transparent);
	}

	.next-label {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--main-color);
	}

	q {
		font-family: var(--font-body);
		font-style: italic;
		font-size: 0.96875rem;
		line-height: 1.4;
		quotes: '“' '”';
	}

	.spacer {
		flex: 1;
	}

	.foot {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
	}

	.stat {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		color: var(--sub-color);
	}

	.foot :global(.primary) {
		flex: none;
		padding: 9px 14px;
		border: 0;
		border-radius: 4px;
		background: var(--main-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: 0.6875rem;
		font-weight: 600;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		text-decoration: none;
		cursor: pointer;
		transition: background 150ms ease;
	}

	.foot :global(.primary:hover),
	.foot :global(.primary:focus-visible) {
		background: color-mix(in srgb, var(--main-color) 85%, var(--text-color));
	}

	/* Mobile: stacked, 16:8 thumbnail, full-width button. */
	@media (max-width: 1023px) {
		.continue {
			grid-template-columns: minmax(0, 1fr);
		}

		.thumb {
			min-height: 0;
			aspect-ratio: 16 / 8;
		}

		.detail {
			padding: 12px 14px 14px;
			--cells-gap: 3px;
			--cell-height: 22px;
		}

		.title {
			font-size: 1.0625rem;
		}

		q {
			font-size: 0.875rem;
		}

		.foot {
			flex-direction: column;
			align-items: stretch;
		}

		.foot :global(.primary) {
			min-height: 44px;
			width: 100%;
		}
	}
</style>
