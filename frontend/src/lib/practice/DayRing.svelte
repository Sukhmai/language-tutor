<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';

	// Conic-gradient ring backing both the sidebar's "Today" ring and the
	// hub's 7 day rings. Per-day chrome (outline, initials) is the caller's.
	let {
		setCount,
		usual,
		closed,
		ghost = false,
		size = 34,
		innerBg = 'var(--bg-color)',
		label
	}: {
		setCount: number;
		usual: number;
		closed: boolean;
		// A ghost slice for the next set's preview, only meaningful for today.
		ghost?: boolean;
		size?: number;
		// The inner disc's background -- matches whatever surface the ring
		// sits on (the sidebar's --sub-alt-color vs. the hub's --bg-color).
		innerBg?: string;
		// Overrides the default "n of usual sets" label (e.g. for excerpts).
		label?: string;
	} = $props();

	const fillFraction = $derived(usual > 0 ? Math.min(setCount / usual, 1) : 0);
	const fillColor = $derived(closed ? 'var(--success-color)' : 'var(--main-color)');
	const ghostFraction = $derived(ghost && !closed && usual > 0 ? Math.min(1 / usual, 1 - fillFraction) : 0);

	const gradient = $derived.by(() => {
		const fillDeg = fillFraction * 360;
		const ghostDeg = fillDeg + ghostFraction * 360;
		const pending = 'color-mix(in srgb, var(--sub-color) 25%, var(--bg-color))';
		return `conic-gradient(${fillColor} 0deg ${fillDeg}deg, color-mix(in srgb, var(--main-color) 30%, transparent) ${fillDeg}deg ${ghostDeg}deg, ${pending} ${ghostDeg}deg 360deg)`;
	});
</script>

<span
	class="day-ring"
	style={`width:${size}px; height:${size}px; background:${gradient}`}
	role="img"
	aria-label={label ?? m.practiceDayRingLabel({ count: setCount, usual })}
>
	<span class="inner" style={`width:${size - 8}px; height:${size - 8}px; background:${innerBg}`}>
		{#if closed}✓{/if}
	</span>
</span>

<style>
	.day-ring {
		display: grid;
		place-items: center;
		flex: none;
		border-radius: 50%;
	}

	.inner {
		display: grid;
		place-items: center;
		border-radius: 50%;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		font-weight: 600;
		color: var(--success-color);
	}
</style>
