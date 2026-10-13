<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import { page } from '$app/state';
	import { invalidate } from '$app/navigation';
	import TextProgress from '$lib/TextProgress.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { enhance } from '$app/forms';
	import Button from '$lib/ui/Button.svelte';
	import { APP_NAME } from '$lib/brand';
	import { mobile } from '$lib/mobile.svelte';
	import { readerUi } from '$lib/readerUi.svelte';
	import { selection } from '$lib/selection.svelte';
	import { captureAnalytics } from '$lib/analytics';
	import SessionArc from '$lib/SessionArc.svelte';
	import ExcerptStart from '$lib/ExcerptStart.svelte';
	import ExcerptStrip from '$lib/ExcerptStrip.svelte';
	import { excerptPanel, scrollToExcerpt } from '$lib/excerptState.svelte';
	import { formatClock, formatClockRange } from '$lib/formatClock';
	import {
		buildExcerptEntries,
		doneCount,
		nextEntry,
		type ExcerptEntry
	} from '$lib/practice/excerpts';
	import { extractVideoId } from '$lib/youtubeId';
	import { isAnonymous, isPreview, readerKeyFor } from '$lib/ensureSession';
	import SharePreviewBanner from '$lib/SharePreviewBanner.svelte';
	import { activeCourse, courseKey, sameCourse, type Course } from '$lib/course';
	import { adoptCourse } from '$lib/courseSwitch';
	import { languageDisplayName } from '$lib/languages';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import type { ReaderData, ReaderForm } from '$lib/readerData';

	// Rendered by both `/` (the visitor's latest thread, or the anonymous
	// welcome lesson) and `/thread/[id]`, so a first visit and a later one are
	// the same reader.
	let {
		data,
		form,
		title
	}: {
		data: ReaderData;
		form: ReaderForm;
		/** Replaces the thread-derived <title>, for pages that own their head. */
		title?: string;
	} = $props();

	// Feed the mobile top-bar eyebrow ({LANG} · material).
	$effect(() => {
		readerUi.setEyebrowLang(data.text.language);
	});
	onDestroy(() => readerUi.setEyebrowLang(''));

	const videoId = $derived(data.text.source === 'youtube' ? extractVideoId(data.text.url) : null);

	// --- Share link copy feedback ------------------------------------------
	let copied = $state(false);
	let copiedTimer: ReturnType<typeof setTimeout> | undefined;
	function copyLink(link: string) {
		void navigator.clipboard.writeText(link).then(() => {
			copied = true;
			clearTimeout(copiedTimer);
			copiedTimer = setTimeout(() => (copied = false), 1800);
		});
	}
	onDestroy(() => clearTimeout(copiedTimer));

	// --- The course follows the video --------------------------------------
	// The worker re-homes a video to the course matching the language actually
	// spoken in it (e.g. an English video submitted on the Spanish course). The
	// thread then belongs to a course other than the learner's active one, so
	// switch them to it and say why. Also covers opening such a thread later.
	// One attempt per text and course, so a refused switch can't retry in a loop.
	let courseNotice = $state<string | null>(null);
	const adoptAttempted = new Set<string>();

	function followTextCourse(course: Course) {
		if (isAnonymous() || isPreview()) return; // no user, or not their text: the course can't move
		const from = activeCourse();
		if (sameCourse(course, from)) return;
		const attempt = `${data.text.id}:${courseKey(course)}`;
		if (adoptAttempted.has(attempt)) return;
		adoptAttempted.add(attempt);
		void adoptCourse(from, course).then((switched) => {
			if (switched) courseNotice = languageDisplayName(course.language, getLocale());
		});
	}
	$effect(() => {
		followTextCourse({ language: data.text.language, targetLanguage: data.text.targetLanguage });
	});

	// --- Video excerpts ----------------------------------------------------
	// Suggested excerpts merged with the learner's sets on this video; shared
	// with the study panel card through excerptPanel.
	const excerptEntries = $derived(
		videoId ? buildExcerptEntries(data.excerpts?.suggestions ?? [], data.excerptSets?.sets ?? []) : []
	);
	$effect(() => {
		excerptPanel.publish({
			threadId: data.thread.id,
			textId: data.text.id,
			entries: excerptEntries
		});
	});
	onDestroy(() => excerptPanel.clear(data.thread.id));

	function playingIn(entry: ExcerptEntry): boolean {
		return (
			isPlaying &&
			entry.hasAudio &&
			currentTimeMillis !== null &&
			currentTimeMillis >= entry.startMillis &&
			currentTimeMillis < entry.endMillis
		);
	}

	// The strip under the video: once the playhead passes an excerpt's end
	// with >= 70% of it watched, offer it, at most once per excerpt per page
	// load. Dismissed offers collapse into a "▶ N ready" pill.
	const STRIP_WATCHED_SHARE = 0.7;
	let excerptWatchedMs = new Map<number, number>();
	let excerptOffered = new Set<number>();
	let lastExcerptPositionMs: number | null = null;
	let stripEntry = $state<ExcerptEntry | null>(null);
	let readyStarts = $state<number[]>([]);

	function trackExcerptWatch(positionMs: number) {
		const previous = lastExcerptPositionMs;
		lastExcerptPositionMs = positionMs;
		if (previous === null) return;
		const delta = positionMs - previous;
		// Seeks (jumps, or backwards) don't count as watching.
		if (delta <= 0 || delta > 1000) return;
		for (const entry of excerptEntries) {
			if (!entry.hasAudio || entry.state === 'done') continue;
			if (previous >= entry.startMillis && previous < entry.endMillis) {
				excerptWatchedMs.set(entry.tokenStart, (excerptWatchedMs.get(entry.tokenStart) ?? 0) + delta);
			}
			const crossedEnd = previous < entry.endMillis && positionMs >= entry.endMillis;
			if (!crossedEnd || excerptOffered.has(entry.tokenStart)) continue;
			const watched = excerptWatchedMs.get(entry.tokenStart) ?? 0;
			if (watched < STRIP_WATCHED_SHARE * (entry.endMillis - entry.startMillis)) continue;
			if (selection.askOpen || selection.focusOpen) continue;
			excerptOffered.add(entry.tokenStart);
			if (stripEntry) dismissStrip();
			stripEntry = entry;
			captureAnalytics('practice excerpt offered', {
				text_id: data.text.id,
				language: data.text.language,
				token_start: entry.tokenStart
			});
		}
	}

	function dismissStrip() {
		const entry = stripEntry;
		stripEntry = null;
		if (entry && !readyStarts.includes(entry.tokenStart)) readyStarts = [...readyStarts, entry.tokenStart];
	}

	// Ask / Shadow take over the column; the strip steps aside for them.
	$effect(() => {
		if ((selection.askOpen || selection.focusOpen) && stripEntry) dismissStrip();
	});

	const nextExcerpt = $derived(nextEntry(excerptEntries));
	const excerptsDone = $derived(doneCount(excerptEntries));

	// --- YouTube IFrame Player API -----------------------------------------
	// Loaded once per page; the iframe needs enablejsapi=1 and an id for the
	// player constructor to attach to. Everything below is a no-op (embedUrl
	// stays null, no video) for pasted-text threads.
	let iframeEl: HTMLIFrameElement | undefined = $state();
	let videoFrameEl: HTMLDivElement | undefined = $state();
	let player: YTPlayer | undefined;
	let playerReady = false;
	let pendingSeekMillis: number | null = null;
	let currentTimeMillis = $state<number | null>(null);
	let durationMillis = $state<number | null>(null);
	let isPlaying = $state(false);
	let pollTimer: number | undefined;
	// Last player reading and when it was taken, so the word highlight can
	// extrapolate between 250ms polls (words are ~260ms long at the median).
	let clockMillis: number | null = null;
	let clockAt = 0;
	let clockRate = 1;
	let playbackTracked = false;
	let watchedSeconds = 0;
	let lastWatchPositionSeconds: number | null = null;
	let reachedMilestones = new Set<number>();

	type YTPlayer = {
		getCurrentTime(): number;
		getPlaybackRate?(): number;
		getDuration(): number;
		getPlayerState(): number;
		seekTo(seconds: number, allowSeekAhead: boolean): void;
		cueVideoById(opts: { videoId: string; startSeconds: number }): void;
		playVideo(): void;
		pauseVideo(): void;
		destroy(): void;
	};
	type YTNamespace = {
		Player: new (
			el: HTMLIFrameElement,
			opts: { events: { onReady: () => void; onStateChange: (e: { data: number }) => void } }
		) => YTPlayer;
		PlayerState: { PLAYING: number };
	};

	function syncClock(positionSeconds: number) {
		clockMillis = positionSeconds * 1000;
		clockAt = performance.now();
		clockRate = player?.getPlaybackRate?.() || 1;
	}

	// Playhead in ms, extrapolated while playing. Not reactive: the word
	// highlight reads it from its own animation-frame loop.
	function playheadMillis(): number | null {
		if (clockMillis === null) return null;
		if (!isPlaying) return clockMillis;
		return clockMillis + (performance.now() - clockAt) * clockRate;
	}

	// A play click before the player is ready (it is built asynchronously
	// after the IFrame API script loads) is remembered and applied on ready,
	// rather than dropped.
	let pendingPlay = false;

	function togglePlay() {
		if (!player || !playerReady) {
			pendingPlay = true;
			return;
		}
		// Read the live state: `isPlaying` only follows state-change events and
		// can be stale right after an autoplay-blocked playVideo().
		const YT = ytWindow().YT;
		const playing = YT ? player.getPlayerState() === YT.PlayerState.PLAYING : isPlaying;
		if (playing) player.pauseVideo();
		else player.playVideo();
	}
	// The IFrame Player API attaches itself to the global `window` object;
	// there's no module to import. Cast at the boundary rather than widening
	// the ambient Window type for the whole app.
	type YTWindow = Window & { YT?: YTNamespace; onYouTubeIframeAPIReady?: () => void };
	function ytWindow(): YTWindow {
		return window as unknown as YTWindow;
	}

	function loadIframeApi(): Promise<YTNamespace> {
		return new Promise((resolve) => {
			const win = ytWindow();
			if (win.YT?.Player) {
				resolve(win.YT);
				return;
			}
			const previous = win.onYouTubeIframeAPIReady;
			win.onYouTubeIframeAPIReady = () => {
				previous?.();
				resolve(win.YT!);
			};
			if (!document.querySelector('script[data-youtube-iframe-api]')) {
				const script = document.createElement('script');
				script.src = 'https://www.youtube.com/iframe_api';
				script.dataset.youtubeIframeApi = 'true';
				document.head.appendChild(script);
			}
		});
	}

	function startPolling() {
		stopPolling();
		pollTimer = window.setInterval(() => {
			if (!player) return;
			const YT = ytWindow().YT;
			if (YT && player.getPlayerState() !== YT.PlayerState.PLAYING) return;
			const positionSeconds = player.getCurrentTime();
			currentTimeMillis = Math.round(positionSeconds * 1000);
			syncClock(positionSeconds);
			trackExcerptWatch(currentTimeMillis);
			if (lastWatchPositionSeconds !== null) {
				const delta = positionSeconds - lastWatchPositionSeconds;
				if (delta > 0 && delta < 2) watchedSeconds += delta;
			}
			lastWatchPositionSeconds = positionSeconds;
			captureVideoMilestones(positionSeconds);
			if (watchedSeconds >= 30) flushVideoWatchTime();
		}, 250);
	}

	function captureVideoMilestones(positionSeconds: number) {
		const durationSeconds = (durationMillis ?? 0) / 1000;
		if (durationSeconds <= 0) return;
		const percent = (positionSeconds / durationSeconds) * 100;
		for (const milestone of [25, 50, 75, 90]) {
			if (percent >= milestone && !reachedMilestones.has(milestone)) {
				reachedMilestones.add(milestone);
				captureAnalytics('video watch milestone reached', {
					text_id: data.text.id,
					language: data.text.language,
					milestone_percent: milestone,
					duration_seconds: Math.round(durationSeconds)
				});
			}
		}
	}

	function flushVideoWatchTime() {
		if (watchedSeconds < 1) return;
		captureAnalytics('video watch time recorded', {
			text_id: data.text.id,
			language: data.text.language,
			watch_seconds: Math.round(watchedSeconds),
			position_seconds: Math.round((currentTimeMillis ?? 0) / 1000)
		});
		watchedSeconds = 0;
	}

	function startParamMillis(raw: string | null): number | null {
		const seconds = Number(raw);
		return raw && Number.isFinite(seconds) && seconds > 0 ? Math.round(seconds * 1000) : null;
	}

	function stopPolling() {
		if (pollTimer !== undefined) window.clearInterval(pollTimer);
		pollTimer = undefined;
	}

	$effect(() => {
		if (!videoId || !iframeEl) return;
		const iframe = iframeEl;
		let cancelled = false;
		let ownedPlayer: YTPlayer | undefined;
		player = undefined;
		playerReady = false;
		// ?t=<seconds> (e.g. a recap's "Open at 0:42") seeks once the player
		// is ready. Read untracked so a later URL change doesn't rebuild it.
		pendingPlay = false;
		pendingSeekMillis = untrack(() => startParamMillis(page.url.searchParams.get('t')));
		currentTimeMillis = null;
		playbackTracked = false;
		watchedSeconds = 0;
		lastWatchPositionSeconds = null;
		reachedMilestones = new Set<number>();
		excerptWatchedMs = new Map<number, number>();
		excerptOffered = new Set<number>();
		lastExcerptPositionMs = null;
		stripEntry = null;
		readyStarts = [];
		loadIframeApi().then((YT) => {
			if (cancelled) return;
			ownedPlayer = new YT.Player(iframe, {
				events: {
					onReady: () => {
						if (cancelled || !ownedPlayer) return;
						player = ownedPlayer;
						playerReady = true;
						durationMillis = Math.round(ownedPlayer.getDuration() * 1000);
						startPolling();

						const pending = pendingSeekMillis;
						pendingSeekMillis = null;
						if (pending !== null) {
							// Cue at the start offset rather than seekTo: with no
							// user gesture yet the player stays unstarted, and a
							// seek on an unstarted player (Shorts) is lost on play.
							ownedPlayer.cueVideoById({ videoId, startSeconds: pending / 1000 });
							ownedPlayer.playVideo();
						} else if (pendingPlay) {
							ownedPlayer.playVideo();
						}
						pendingPlay = false;
					},
					onStateChange: (event: { data: number }) => {
						// A state change (play/pause/seek) means the poll loop's
						// throttled read is stale until the next tick; refresh
						// immediately so a seek is reflected without a 250ms lag.
						if (!cancelled && ownedPlayer) {
							currentTimeMillis = Math.round(ownedPlayer.getCurrentTime() * 1000);
							syncClock(ownedPlayer.getCurrentTime());
							const YT = ytWindow().YT;
							const nowPlaying = YT ? event.data === YT.PlayerState.PLAYING : event.data === 1;
							if (nowPlaying && !playbackTracked) {
								playbackTracked = true;
								captureAnalytics('video playback started', {
									text_id: data.text.id,
									language: data.text.language,
									duration_seconds: Math.round(ownedPlayer.getDuration())
								});
							}
							if (!nowPlaying && isPlaying) flushVideoWatchTime();
							isPlaying = nowPlaying;
							lastWatchPositionSeconds = nowPlaying ? ownedPlayer.getCurrentTime() : null;
							if (!nowPlaying) lastExcerptPositionMs = null;
							if (durationMillis === null || durationMillis === 0) {
								durationMillis = Math.round(ownedPlayer.getDuration() * 1000);
							}
						}
					}
				}
			});
		});
		return () => {
			flushVideoWatchTime();
			cancelled = true;
			stopPolling();
			playerReady = false;
			pendingSeekMillis = null;
			currentTimeMillis = null;
			clockMillis = null;
			durationMillis = null;
			isPlaying = false;
			if (player === ownedPlayer) player = undefined;
			ownedPlayer?.destroy();
		};
	});

	function seekTo(millis: number) {
		captureAnalytics('video transcript seeked', {
			text_id: data.text.id,
			language: data.text.language,
			position_seconds: Math.round(millis / 1000)
		});
		if (!player || !playerReady) {
			pendingSeekMillis = millis;
			return;
		}
		player.seekTo(millis / 1000, true);
		player.playVideo();
	}

	// --- Whole-text audio alignment, for transcript sync -------------------
	let tokenTimings = $state<Map<number, { startMillis: number; endMillis: number }> | null>(null);
	// Bumped when the pipeline's align step completes, so a page opened
	// before alignment finished refetches instead of keeping its 404.
	let timingsVersion = $state(0);

	$effect(() => {
		const activeVideoId = videoId;
		const textId = data.text.id;
		void timingsVersion;
		tokenTimings = null;
		if (!activeVideoId) return;
		let cancelled = false;
		fetch(`/api/text/${textId}/timing`, { headers: { accept: 'application/json' } })
			.then((res) => (res.ok ? res.json() : null))
			.then((body: { timings: { position: number; startMillis: number; endMillis: number }[] } | null) => {
				if (cancelled || !body) return;
				tokenTimings = new Map(body.timings.map((t) => [t.position, t]));
			})
			.catch(() => {
				// No alignment yet (still processing, or a text with no native
				// audio track) -- sync features simply stay off.
			});
		return () => {
			cancelled = true;
		};
	});

	// Data loaded outside TextProgress's poll, refreshed as the pipeline
	// steps it depends on land.
	function handleStepComplete(key: string) {
		if (key === 'align') timingsVersion++;
		else if (key === 'excerpts') void invalidate('app:thread-excerpts');
	}

	// --- Auto-pause on Ask/Shadow takeover, or phrase-audio playback --------
	// The phrase "Listen" action plays its own audio clip; let it not fight the
	// video for the ear.
	$effect(() => {
		if (selection.askOpen || selection.focusOpen || selection.action === 'listen') {
			player?.pauseVideo();
		}
	});

	// Mobile: the video shrinks to a transport strip once the study sheet
	// passes peek. The iframe is never unmounted -- this is a CSS size change
	// only, so playback position and the API handshake survive.
	const videoCollapsed = $derived(mobile.active && readerUi.videoCollapsed);
</script>

{#snippet excerptHeader(entry: ExcerptEntry)}
	<div class="excerpt-header">
		<span class="excerpt-range">
			{entry.hasAudio ? formatClockRange(entry.startMillis, entry.endMillis) : m.excerptTextOnly()}
			{#if playingIn(entry)}<span class="playing" title={m.excerptPlaying()}> ●</span>{/if}
		</span>
		{#if entry.done}
			<a class="excerpt-done" href={`/practice/video/${entry.done.setId}/recap`}>
				<span class="excerpt-arc"><SessionArc items={entry.done.items} size="rail" variant="historical" /></span>
				<b>{entry.done.correct}/{entry.done.graded}</b>
				<span class="excerpt-recap">{m.excerptRecap()}</span>
			</a>
		{:else}
			<ExcerptStart
				threadId={data.thread.id}
				textId={data.text.id}
				excerpt={entry}
				activeSetId={entry.activeSetId}
				variant={entry.state === 'next' ? 'filled' : 'outline'}
			/>
		{/if}
	</div>
{/snippet}

<svelte:head>
	<title>{title ?? `${data.thread.title || data.thread.preview || 'Study thread'} · ${APP_NAME}`}</title>
</svelte:head>

<main>
	{#if page.data.sharePreview}
		<SharePreviewBanner shareId={page.data.sharePreview.shareId} {form} />
	{/if}
	{#if videoId}
		<div bind:this={videoFrameEl} class="video-frame" class:collapsed={videoCollapsed}>
			<!-- Clips the embed (and the collapsed mobile transport) while the
			     frame itself stays overflow-visible for the excerpt strip. -->
			<div class="video-clip">
				{#key videoId}
					<iframe
						bind:this={iframeEl}
						src={`https://www.youtube-nocookie.com/embed/${videoId}?enablejsapi=1&playsinline=1`}
						title={data.thread.title || 'YouTube video'}
						allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share"
						allowfullscreen
					></iframe>
				{/key}
				{#if videoCollapsed}
					<div class="transport" aria-label={m.videoTransportLabel()}>
						<button
							type="button"
							class="transport-play"
							aria-label={isPlaying ? m.videoPauseLabel() : m.videoPlayLabel()}
							onclick={togglePlay}
						>
							{isPlaying ? '❚❚' : '▶'}
						</button>
						<span class="transport-time">
							{formatClock(currentTimeMillis)} / {formatClock(durationMillis)}
						</span>
					</div>
				{/if}
				{#if readyStarts.length > 0 && !stripEntry && !videoCollapsed}
					<button type="button" class="ready-pill" onclick={() => scrollToExcerpt(readyStarts[0])}>
						▶ {m.excerptReady({ count: readyStarts.length })}
					</button>
				{/if}
			</div>
			{#if stripEntry}
				{#key stripEntry.tokenStart}
					<ExcerptStrip
						entry={stripEntry}
						threadId={data.thread.id}
						textId={data.text.id}
						ondismiss={dismissStrip}
					/>
				{/key}
			{/if}
		</div>
	{/if}
	{#if courseNotice}
		<p class="course-notice" role="status">
			<span>{m.courseAutoSwitched({ language: courseNotice })}</span>
			<button type="button" onclick={() => (courseNotice = null)} aria-label={m.courseAutoSwitchedDismiss()}>×</button>
		</p>
	{/if}
	<p class="eyebrow">{data.text.language.toUpperCase()} · material</p>
	<h1>{data.thread.title || data.thread.preview}</h1>
	{#if !isAnonymous() && data.text.analyzedAt && (page.url.pathname === `/thread/${data.thread.id}` || page.url.pathname === '/')}
		<div class="share-tools">
			{#if form?.shareId}
				{@const link = `${page.url.origin}/share/${form.shareId}`}
				<div class="share-link" role="status">
					<input aria-label={m.shareLinkLabel()} readonly value={link} onfocus={(e) => e.currentTarget.select()} />
					<Button variant={copied ? 'primary' : 'secondary'} onclick={() => copyLink(link)} aria-live="polite">
						{#if copied}
							<svg class="copied-check" viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
								<path d="M2 6.5 4.8 9 10 3" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
							</svg>
							{m.shareCopied()}
						{:else}
							{m.shareCopy()}
						{/if}
					</Button>
					<form method="POST" action={`/thread/${data.thread.id}?/revokeShare`} use:enhance>
						<Button type="submit" variant="ghost" aria-label={m.shareTurnOff()} title={m.shareTurnOff()}>
							<svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
								<path d="M2.5 2.5l7 7M9.5 2.5l-7 7" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
							</svg>
						</Button>
					</form>
				</div>
				<p class="share-hint">{m.shareHint()}</p>
			{:else}
				<form method="POST" action={`/thread/${data.thread.id}?/createShare`} use:enhance>
					<Button type="submit" variant="secondary">{m.shareLesson()}</Button>
				</form>
				{#if form?.shareRevoked}<p class="share-hint" role="status">{m.shareTurnedOff()}</p>{/if}
				{#if form?.shareError}<p class="share-error" role="alert">{form.shareError}</p>{/if}
			{/if}
		</div>
	{/if}
	{#if videoId}
		{#if excerptEntries.length > 0}
			<button
				type="button"
				class="excerpt-count"
				onclick={() => scrollToExcerpt((nextExcerpt ?? excerptEntries[0]).tokenStart)}
			>
				<span class="excerpt-count-mark" aria-hidden="true"></span>
				<span>{m.excerptCountLink({ count: excerptEntries.length, done: excerptsDone })}</span>
				<span aria-hidden="true">↓</span>
			</button>
		{:else if !data.text.analyzedAt}
			<p class="excerpt-note">{m.excerptProcessing()}</p>
		{/if}
		{#if form && 'practiceError' in form && form.practiceError}
			<p class="excerpt-error" role="alert">{form.practiceError}</p>
		{/if}
	{/if}
	<hr />
	{#key readerKeyFor(data.thread.id)}
		<TextProgress
			textId={data.text.id}
			initialText={data.text}
			initialSavedSenses={data.savedSenses}
			threadTitle={data.thread.title || data.thread.preview}
			{tokenTimings}
			{currentTimeMillis}
			{playheadMillis}
			{isPlaying}
			onSeek={videoId ? seekTo : undefined}
			onStepComplete={videoId ? handleStepComplete : undefined}
			onCourse={videoId ? followTextCourse : undefined}
			scrollObstruction={videoFrameEl}
			excerpts={excerptEntries}
			{excerptHeader}
		/>
	{/key}
</main>

<style>
	.share-tools { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; margin-top: 14px; }
	.share-tools form { margin: 0; }
	.share-link { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; width: 100%; }
	.share-link input { flex: 1 1 14rem; min-width: 0; box-sizing: border-box; padding: 0.45rem 0.7rem; border: 1px solid var(--sub-color); border-radius: var(--radius-sm); background: var(--sub-alt-color); color: var(--text-color); font-family: var(--font-mono); font-size: var(--text-label-md); }
	.share-link input:focus-visible { outline: var(--focus-ring); outline-offset: var(--focus-offset); }
	.copied-check { animation: copied-pop 260ms var(--ease-sheet); }
	@keyframes copied-pop { from { transform: scale(0.4); opacity: 0; } to { transform: scale(1); opacity: 1; } }
	@media (prefers-reduced-motion: reduce) { .copied-check { animation: none; } }
	.share-hint { margin: 0; font-size: var(--text-body-sm); line-height: var(--leading-body); color: var(--sub-color); }
	.share-error { margin: 0; font-size: var(--text-body-md); color: var(--error-color); }
	/* position: relative is the containing block for the selection ribbon and
	   the Shadow / Ask column takeovers rendered inside TextProgress. */
	main { position: relative; flex: 1 1 auto; min-width: 0; max-width: 40rem; margin: 0 auto; padding: 4rem 1.5rem 6rem; }
	.video-frame {
		position: sticky;
		top: 1rem;
		z-index: 5;
		aspect-ratio: 16 / 9;
		margin-bottom: 2rem;
		background: var(--sub-alt-color);
		border-radius: var(--radius-sm);
		box-shadow: var(--elev-popover);
	}
	.video-clip { position: absolute; inset: 0; overflow: hidden; border-radius: var(--radius-sm); }
	.video-frame iframe { display: block; width: 100%; height: 100%; border: 0; }
	.ready-pill {
		position: absolute;
		top: 10px;
		right: 10px;
		z-index: 3;
		display: flex;
		align-items: center;
		gap: 6px;
		padding: 5px 9px;
		border: 0;
		border-radius: var(--radius-pill);
		background: color-mix(in srgb, var(--text-color) 82%, transparent);
		color: var(--bg-color);
		box-shadow: var(--elev-popover);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		cursor: pointer;
	}
	.eyebrow { margin: 0 0 .6rem; font-family: var(--font-mono); font-size: var(--text-label-md); letter-spacing: var(--tracking-label); text-transform: uppercase; color: var(--sub-color); }
	h1 { margin: 0; font-family: var(--font-display); font-size: var(--text-page); font-weight: 500; line-height: 1.15; }
	.excerpt-count {
		display: inline-flex;
		align-items: center;
		gap: 10px;
		margin-top: 14px;
		padding: 0;
		border: 0;
		background: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--main-color);
		cursor: pointer;
	}
	.excerpt-count:hover span:nth-child(2) { text-decoration: underline; text-underline-offset: 3px; }
	.excerpt-count-mark { display: inline-block; width: 7px; height: 14px; border: 1.5px solid var(--main-color); border-left: none; }
	.course-notice { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; margin: 0 0 1.2rem; padding: .6rem .8rem; border-radius: var(--radius-sm); background: var(--sub-alt-color); font-size: var(--text-body-md); color: var(--text-color); }
	.course-notice button { flex: none; padding: 0 .25rem; border: 0; background: none; font-size: var(--text-title-sm); line-height: 1; color: var(--sub-color); cursor: pointer; }
	.excerpt-note { margin: 14px 0 0; font-size: var(--text-body-md); color: var(--sub-color); }
	.excerpt-error { margin: 14px 0 0; color: var(--error-color); font-size: var(--text-body-md); }
	.excerpt-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		line-height: 1.3;
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}
	.excerpt-range { white-space: nowrap; }
	.playing { color: var(--live-color); }
	.excerpt-done { display: flex; align-items: center; gap: 10px; color: var(--success-color); text-decoration: none; }
	.excerpt-arc { display: block; width: 64px; }
	.excerpt-done b { font-weight: 600; }
	.excerpt-recap { text-decoration: underline; text-underline-offset: 3px; }
	hr { margin: 1.6rem 0 2rem; border: none; border-top: 1px solid var(--sub-color); opacity: .35; }

	.transport {
		position: absolute;
		inset: 0;
		z-index: 2;
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 0 12px;
		background: color-mix(in srgb, var(--sub-alt-color) 94%, transparent);
	}

	.transport-play {
		display: grid;
		place-items: center;
		width: 34px;
		height: 34px;
		flex: 0 0 auto;
		border: 1px solid var(--main-color);
		border-radius: 50%;
		background: var(--bg-color);
		color: var(--main-color);
		font-size: var(--text-label-sm);
		line-height: 1;
		cursor: pointer;
	}

	.transport-time {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	@media (max-width: 700px) {
		main {
			padding: 0.5rem 1.25rem calc(120px + env(safe-area-inset-bottom, 0));
		}

		.video-frame {
			top: calc(44px + env(safe-area-inset-top, 0));
			margin-bottom: 1.25rem;
			transition:
				height 220ms ease,
				aspect-ratio 220ms ease;
		}

		.video-frame.collapsed {
			height: 74px;
			aspect-ratio: auto;
		}

	}
</style>
