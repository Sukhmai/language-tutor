<script lang="ts">
	import { onMount } from 'svelte';
	import { m } from '$lib/paraglide/messages.js';
	import SessionArc from '$lib/SessionArc.svelte';
	import ExcerptStart from '$lib/ExcerptStart.svelte';
	import { formatClockRange } from '$lib/formatClock';
	import { VIDEO_SET_SHAPE } from '$lib/practice/videoSets';
	import type { ExcerptEntry } from '$lib/practice/excerpts';

	// Hangs under the sticky video frame once an excerpt has just been
	// watched. Counts down and dismisses itself; it never pauses the video.
	let {
		entry,
		threadId,
		textId,
		ondismiss
	}: { entry: ExcerptEntry; threadId: string; textId: string; ondismiss: () => void } = $props();

	const LIFETIME_MS = 12_000;

	onMount(() => {
		const timer = window.setTimeout(ondismiss, LIFETIME_MS);
		return () => window.clearTimeout(timer);
	});
</script>

<div class="strip" role="status" aria-label={m.excerptStripLabel()} style={`--lifetime:${LIFETIME_MS}ms`}>
	<div class="strip-row">
		<span class="check" aria-hidden="true">✓</span>
		<span class="time">{formatClockRange(entry.startMillis, entry.endMillis)}</span>
		<span class="arc"><SessionArc items={VIDEO_SET_SHAPE} size="rail" variant="preview" /></span>
		<span class="spacer"></span>
		<ExcerptStart {threadId} {textId} excerpt={entry} activeSetId={entry.activeSetId} variant="strip" />
		<button type="button" class="close" aria-label={m.excerptDismiss()} onclick={ondismiss}>×</button>
	</div>
	<div class="timer" aria-hidden="true"><span></span></div>
</div>

<style>
	.strip {
		position: absolute;
		top: 100%;
		right: 0;
		left: 0;
		z-index: 6;
		display: flex;
		flex-direction: column;
		border: 1px solid var(--main-color);
		border-top: none;
		border-radius: 0 0 var(--radius-sm) var(--radius-sm);
		background: var(--bg-color);
		box-shadow: var(--elev-popover);
		animation: strip-in 420ms var(--ease-sheet);
	}

	.strip-row {
		display: flex;
		align-items: center;
		gap: 14px;
		padding: 10px 12px 10px 16px;
	}

	.check {
		display: grid;
		flex: none;
		place-items: center;
		width: 22px;
		height: 22px;
		border-radius: 50%;
		background: var(--main-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
	}

	.time {
		flex: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--main-color);
	}

	.arc {
		flex: 1;
		min-width: 0;
		max-width: 180px;
	}

	.spacer {
		flex: 1;
	}

	.close {
		display: grid;
		flex: none;
		place-items: center;
		width: 30px;
		height: 30px;
		border: 1px solid color-mix(in srgb, var(--sub-color) 45%, transparent);
		border-radius: var(--radius-sm);
		background: none;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		cursor: pointer;
	}

	.close:hover {
		color: var(--main-color);
		border-color: var(--main-color);
	}

	.timer {
		height: 2px;
		background: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
	}

	.timer span {
		display: block;
		height: 2px;
		background: var(--sub-color);
		transform-origin: left;
		animation: countdown var(--lifetime) linear forwards;
	}

	@keyframes strip-in {
		from {
			opacity: 0;
			transform: translateY(-100%);
		}
		to {
			opacity: 1;
			transform: translateY(0);
		}
	}

	@keyframes countdown {
		from {
			transform: scaleX(1);
		}
		to {
			transform: scaleX(0);
		}
	}

	@media (max-width: 700px) {
		.strip-row {
			gap: 10px;
			padding: 8px 10px;
		}

		.arc {
			display: none;
		}
	}
</style>
