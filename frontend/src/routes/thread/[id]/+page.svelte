<script lang="ts">
	import TextProgress from '$lib/TextProgress.svelte';
	import { selection } from '$lib/selection.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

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
	let player: YTPlayer | undefined;
	let playerReady = false;
	let pendingSeekMillis: number | null = null;
	let currentTimeMillis = $state<number | null>(null);
	let pollTimer: number | undefined;

	type YTPlayer = {
		getCurrentTime(): number;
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
			currentTimeMillis = Math.round(player.getCurrentTime() * 1000);
		}, 250);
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
		loadIframeApi().then((YT) => {
			if (cancelled) return;
			ownedPlayer = new YT.Player(iframe, {
				events: {
					onReady: () => {
						if (cancelled || !ownedPlayer) return;
						player = ownedPlayer;
						playerReady = true;
						startPolling();

						const pending = pendingSeekMillis;
						pendingSeekMillis = null;
						if (pending !== null) {
							ownedPlayer.seekTo(pending / 1000, true);
							ownedPlayer.playVideo();
						}
					},
					onStateChange: () => {
						// A state change (play/pause/seek) means the poll loop's
						// throttled read is stale until the next tick; refresh
						// immediately so a seek is reflected without a 250ms lag.
						if (!cancelled && ownedPlayer) {
							currentTimeMillis = Math.round(ownedPlayer.getCurrentTime() * 1000);
						}
					}
				}
			});
		});
		return () => {
			cancelled = true;
			stopPolling();
			playerReady = false;
			pendingSeekMillis = null;
			currentTimeMillis = null;
			if (player === ownedPlayer) player = undefined;
			ownedPlayer?.destroy();
		};
	});

	function seekTo(millis: number) {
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

	// --- Auto-pause on Ask/Shadow takeover -----------------------------------
	$effect(() => {
		if (selection.askOpen || selection.focusOpen) player?.pauseVideo();
	});
</script>

<svelte:head>
	<title>{data.thread.title || data.thread.preview || 'Study thread'}</title>
</svelte:head>

<main>
	{#if videoId}
		<div class="video-frame">
			{#key videoId}
				<iframe
					bind:this={iframeEl}
					src={`https://www.youtube-nocookie.com/embed/${videoId}?enablejsapi=1&playsinline=1`}
					title={data.thread.title || 'YouTube video'}
					allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share"
					allowfullscreen
				></iframe>
			{/key}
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
</style>
