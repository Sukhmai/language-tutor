<script lang="ts">
	import { invalidate } from '$app/navigation';
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { mobile } from '$lib/mobile.svelte';
	import { rememberReturnTo } from '$lib/returnTo';

	const DUE_COUNT_REFRESH_MS = 60_000;

	let {
		showReturnToTexts = false,
		variant = 'panel',
		paused = false
	}: {
		// Swap the Vocabulary link for a "return to texts" control -- used
		// wherever this renders on top of the vocabulary route itself.
		showReturnToTexts?: boolean;
		// 'panel' -- the strip along the top of the desktop study / word panel.
		// 'bar'   -- the compact cluster in the mobile top bar: same links, no
		//            panel chrome, touch sizing.
		variant?: 'panel' | 'bar';
		// bar only: a reader token / phrase inspection has taken over, so the
		// Practice link is replaced by a non-interactive "paused" pill.
		paused?: boolean;
	} = $props();

	// Record where we're leaving from so each destination's Exit can come back
	// here rather than dropping the reader on the default text. Written on click
	// so this stays the only writer.
	function remember() {
		rememberReturnTo(page.url.pathname + page.url.search);
	}

	// A card can become due with no user interaction. Refresh the layout's
	// narrow due-count dependency while this control is mounted; recheck on
	// returning to the tab because background timers are commonly throttled.
	// The reader route mounts both variants at once (panel + hidden mobile bar);
	// only the one matching the current viewport keeps the timer.
	$effect(() => {
		if (variant === 'bar' && !mobile.active) return;
		if (variant === 'panel' && mobile.active) return;

		let refreshInFlight = false;
		async function refreshDueCount() {
			if (refreshInFlight || document.visibilityState !== 'visible') return;
			refreshInFlight = true;
			try {
				await invalidate('app:dueCount');
			} catch {
				// A transient reload failure should not prevent the next interval.
			} finally {
				refreshInFlight = false;
			}
		}

		const timer = window.setInterval(() => void refreshDueCount(), DUE_COUNT_REFRESH_MS);
		const refreshWhenVisible = () => void refreshDueCount();
		document.addEventListener('visibilitychange', refreshWhenVisible);

		return () => {
			window.clearInterval(timer);
			document.removeEventListener('visibilitychange', refreshWhenVisible);
		};
	});
</script>

<div class="strip" class:bar={variant === 'bar'}>
	{#if paused}
		<span class="practice paused">{m.readerPausedLabel()}</span>
	{:else}
		<a href="/practice" class="practice" onclick={remember}>
			<span class="label">{m.practiceLabel()}</span>
		</a>
	{/if}

	<!-- title as well as aria-label: these are icon-only, so sighted users get
	     the hover affordance too. -->
	{#if showReturnToTexts}
		<a href="/" class="icon-action return-to-texts" title={m.returnToTexts()} aria-label={m.returnToTexts()}>
			<span aria-hidden="true">×</span>
		</a>
	{:else}
		<a
			href="/vocab"
			class="icon-action"
			onclick={remember}
			title={m.vocabLabel()}
			aria-label={m.vocabLabel()}
		>
			<svg class="icon" viewBox="0 0 16 16" aria-hidden="true">
				<path
					d="M2.5 3.5 H13.5 M2.5 8 H13.5 M2.5 12.5 H9"
					stroke="currentColor"
					stroke-width="1.3"
					stroke-linecap="round"
					fill="none"
				/>
			</svg>
		</a>
	{/if}

	<a
		href="/assessment"
		class="icon-action"
		onclick={remember}
		title={m.assessmentLabel()}
		aria-label={m.assessmentLabel()}
	>
		<svg class="icon" viewBox="0 0 16 16" aria-hidden="true">
			<path
				d="M3 12.5 L3 8 M6.5 12.5 L6.5 5 M10 12.5 L10 9.5 M13 12.5 L13 3"
				stroke="currentColor"
				stroke-width="1.3"
				stroke-linecap="round"
				fill="none"
			/>
		</svg>
	</a>
</div>

<style>
	.strip {
		display: flex;
		align-items: center;
		gap: 0.625rem;
		padding: 0.875rem 1.125rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
		/* A shade below the panel body. Mixed rather than hardcoded so the
		   codex and eink themes get their own version of "one step down". */
		background: color-mix(in srgb, var(--sub-alt-color) 91%, black);
	}

	.practice {
		display: flex;
		flex: 1 1 auto;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		padding: 0.625rem 0.75rem;
		border: 1px solid var(--main-color);
		border-radius: 4px;
		background: var(--main-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		text-decoration: none;
	}

	.practice:hover {
		background: color-mix(in srgb, var(--main-color) 88%, var(--bg-color));
	}

	.practice.paused {
		border-color: var(--sub-color);
		background: transparent;
		color: var(--sub-color);
	}

	.icon-action {
		display: flex;
		width: 38px;
		height: 38px;
		flex: 0 0 auto;
		align-items: center;
		justify-content: center;
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		color: var(--text-color);
		text-decoration: none;
		transition:
			color 150ms ease,
			border-color 150ms ease;
	}

	.icon-action:hover {
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.return-to-texts {
		font-family: var(--font-body);
		font-size: 1.5rem;
		font-weight: 300;
		line-height: 1;
	}

	.icon {
		width: 1rem;
		height: 1rem;
		flex-shrink: 0;
	}

	/* --- bar variant: the mobile top-bar cluster, no panel chrome --------- */
	.strip.bar {
		gap: 6px;
		padding: 0;
		border-bottom: none;
		background: none;
	}

	.strip.bar .practice {
		flex: 0 0 auto;
		height: 34px;
		padding: 0 12px;
		gap: 6px;
		font-size: 10px;
	}

	.strip.bar .icon-action {
		width: 34px;
		height: 34px;
	}

</style>
