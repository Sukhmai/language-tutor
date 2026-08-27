<script lang="ts">
	let { textId, tokenStart, tokenEnd }: { textId: string; tokenStart: number; tokenEnd: number } = $props();

	let audio: HTMLAudioElement | undefined = $state();
	let loading = $state(false);
	let unavailable = $state(false);
	let endSeconds = 0;

	async function play() {
		if (loading || textId === '' || tokenEnd < tokenStart) return;
		loading = true;
		unavailable = false;
		try {
			const response = await fetch(
				`/api/text/${encodeURIComponent(textId)}/audio?start=${tokenStart}&end=${tokenEnd}`
			);
			if (!response.ok) throw new Error('audio unavailable');
			const playback = (await response.json()) as { url: string; startMillis: number; endMillis: number };
			if (!audio) return;
			endSeconds = playback.endMillis / 1000;
			audio.src = playback.url;
			audio.currentTime = playback.startMillis / 1000;
			await audio.play();
		} catch {
			unavailable = true;
		} finally {
			loading = false;
		}
	}

	function stopAtEnd() {
		if (!audio || endSeconds === 0 || audio.currentTime < endSeconds) return;
		audio.pause();
		audio.currentTime = Math.max(0, endSeconds - 0.01);
	}
</script>

<audio bind:this={audio} preload="none" ontimeupdate={stopAtEnd}></audio>
<button type="button" class="audio-control" onclick={play} disabled={loading}>
	{loading ? 'Loading audio…' : 'Play context'}
</button>
{#if unavailable}<span class="audio-unavailable">Audio is not ready for this passage.</span>{/if}

<style>
	.audio-control { border: 1px solid var(--sub-color); background: transparent; color: var(--text-color); border-radius: .3rem; padding: .42rem .65rem; font: inherit; font-size: .82rem; cursor: pointer; }
	.audio-control:disabled { opacity: .6; cursor: wait; }
	.audio-unavailable { margin-left: .55rem; font-size: .78rem; color: var(--sub-color); }
</style>
