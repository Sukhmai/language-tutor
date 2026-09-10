<script lang="ts">
	import { onDestroy } from 'svelte';
	import TextProgress from '$lib/TextProgress.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import { mobile } from '$lib/mobile.svelte';
	import { readerUi } from '$lib/readerUi.svelte';
	import { selection } from '$lib/selection.svelte';
	import { captureAnalytics } from '$lib/analytics';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// Feed the mobile top-bar eyebrow ({LANG} · material).
	$effect(() => {
		readerUi.setEyebrowLang(data.text.language);
	});
	onDestroy(() => readerUi.setEyebrowLang(''));

	function extractVideoId(rawUrl: string): string | null {
		try {
			const url = new URL(rawUrl);
			const host = url.hostname.toLowerCase().replace(/^www\./, '');
			let videoId = '';

			if (host === 'youtu.be') {
				videoId = url.pathname.slice(1).split('/')[0] ?? '';
			} else if (host === 'youtube.com' || host === 'm.youtube.com') {
				videoId = url.searchParams.get('v') ?? '';
				if (!videoId) {
					for (const prefix of ['/shorts/', '/embed/', '/live/']) {
						if (url.pathname.startsWith(prefix)) {
							videoId = url.pathname.slice(prefix.length).split('/')[0] ?? '';
							break;
						}
					}
				}
			}

			return /^[A-Za-z0-9_-]{11}$/.test(videoId) ? videoId : null;
		} catch {
			return null;
		}
	}

	const videoId = $derived(data.text.source === 'youtube' ? extractVideoId(data.text.url) : null);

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
	let playbackTracked = false;
	let watchedSeconds = 0;
	let lastWatchPositionSeconds: number | null = null;
	let reachedMilestones = new Set<number>();

	type YTPlayer = {
		getCurrentTime(): number;
		getDuration(): number;
		getPlayerState(): number;
		seekTo(seconds: number, allowSeekAhead: boolean): void;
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

	function formatClock(millis: number | null): string {
		if (millis === null || !Number.isFinite(millis)) return '0:00';
		const total = Math.max(0, Math.round(millis / 1000));
		const mm = Math.floor(total / 60);
		const ss = total % 60;
		return `${mm}:${ss.toString().padStart(2, '0')}`;
	}

	function togglePlay() {
		if (!player) return;
		if (isPlaying) player.pauseVideo();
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
		pendingSeekMillis = null;
		currentTimeMillis = null;
		playbackTracked = false;
		watchedSeconds = 0;
		lastWatchPositionSeconds = null;
		reachedMilestones = new Set<number>();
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
							ownedPlayer.seekTo(pending / 1000, true);
							ownedPlayer.playVideo();
						}
					},
					onStateChange: (event: { data: number }) => {
						// A state change (play/pause/seek) means the poll loop's
						// throttled read is stale until the next tick; refresh
						// immediately so a seek is reflected without a 250ms lag.
						if (!cancelled && ownedPlayer) {
							currentTimeMillis = Math.round(ownedPlayer.getCurrentTime() * 1000);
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

	$effect(() => {
		const activeVideoId = videoId;
		const textId = data.text.id;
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

<svelte:head>
	<title>{data.thread.title || data.thread.preview || 'Study thread'} · {APP_NAME}</title>
</svelte:head>

<main>
	{#if videoId}
		<div bind:this={videoFrameEl} class="video-frame" class:collapsed={videoCollapsed}>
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
		</div>
	{/if}
	<p class="eyebrow">{data.text.language.toUpperCase()} · material</p>
	<h1>{data.thread.title || data.thread.preview}</h1>
	<hr />
	{#key data.thread.id}
		<TextProgress
			textId={data.text.id}
			initialText={data.text}
			initialSavedSenses={data.savedSenses}
			threadTitle={data.thread.title || data.thread.preview}
			{tokenTimings}
			{currentTimeMillis}
			onSeek={videoId ? seekTo : undefined}
			scrollObstruction={videoFrameEl}
		/>
	{/key}
</main>

<style>
	/* position: relative is the containing block for the selection ribbon and
	   the Shadow / Ask column takeovers rendered inside TextProgress. */
	main { position: relative; flex: 1 1 auto; min-width: 0; max-width: 40rem; margin: 0 auto; padding: 4rem 1.5rem 6rem; }
	.video-frame {
		position: sticky;
		top: 1rem;
		z-index: 5;
		aspect-ratio: 16 / 9;
		margin-bottom: 2rem;
		overflow: hidden;
		background: var(--sub-alt-color);
		box-shadow: 0 10px 30px -12px rgba(0, 0, 0, 0.5);
	}
	.video-frame iframe { display: block; width: 100%; height: 100%; border: 0; }
	.eyebrow { margin: 0 0 .6rem; font-family: var(--font-mono); font-size: .7rem; letter-spacing: .12em; text-transform: uppercase; color: var(--sub-color); }
	h1 { margin: 0; font-family: var(--font-display); font-size: clamp(1.55rem, 3vw, 2.2rem); font-weight: 500; line-height: 1.15; }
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
		font-size: 10px;
		line-height: 1;
		cursor: pointer;
	}

	.transport-time {
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.12em;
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

		h1 {
			font-size: 25px;
		}
	}
</style>
