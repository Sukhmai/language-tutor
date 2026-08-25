<script lang="ts">
	import { invalidate } from '$app/navigation';
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { rememberReturnTo } from '$lib/returnTo';

	const DUE_COUNT_REFRESH_MS = 60_000;

	let {
		dueCount = 0,
		showReturnToTexts = false
	}: { dueCount?: number; showReturnToTexts?: boolean } = $props();

	// Record where we're leaving from so each destination's Exit can come
	// back here rather than dropping the reader on the default text. Written
	// on click so the panel stays the only writer.
	function remember() {
		rememberReturnTo(page.url.pathname + page.url.search);
	}

	// A card can become due without any user interaction or navigation. Refresh
	// the layout's narrow due-count dependency while this control is mounted;
	// immediately recheck on returning to the tab because background timers are
	// commonly throttled by browsers.
	$effect(() => {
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

<div class="strip">
	<a
		href="/practice"
		class="practice"
		onclick={remember}
		aria-label={dueCount > 0 ? `${m.practiceLabel()} (${dueCount})` : m.practiceLabel()}
	>
		<!-- Icons lifted verbatim from the trigger components this panel
		     replaces. The stacked-card knockout fill has to match whatever the
		     button sits on; in the narrow rail (the only place this icon is
		     shown) that is the panel background. -->
		<svg class="icon" viewBox="0 0 16 16" aria-hidden="true">
			<rect
				x="2.25"
				y="4.5"
				width="9"
				height="6.5"
				rx="1"
				transform="rotate(-9 6.75 7.75)"
				fill="none"
				stroke="currentColor"
				stroke-width="1"
			/>
			<rect
				x="4.5"
				y="3.25"
				width="9"
				height="6.5"
				rx="1"
				fill="var(--sub-alt-color)"
				stroke="currentColor"
				stroke-width="1"
			/>
			<path d="M6.75 6.5 h4.5" stroke="currentColor" stroke-width="0.85" stroke-linecap="round" />
		</svg>
		<span class="label">{m.practiceLabel()}</span>
		{#if dueCount > 0}
			<span class="badge">{dueCount > 99 ? '99+' : dueCount}</span>
		{/if}
	</a>

	<!-- title as well as aria-label: these are icon-only, so sighted users
	     need the hover affordance too. -->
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

	.badge {
		display: flex;
		min-width: 1.125rem;
		height: 1.125rem;
		align-items: center;
		justify-content: center;
		padding: 0 0.3rem;
		border-radius: 999px;
		background: color-mix(in srgb, var(--bg-color) 80%, transparent);
		color: var(--main-color);
		font-size: 0.625rem;
		line-height: 1;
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

	/* Wide panel: Practice reads as a labelled button, so its icon is
	   redundant next to the word. The rail below flips this. */
	.practice .icon {
		display: none;
	}

	@media (max-width: 1100px) {
		.strip {
			flex-direction: column;
			align-items: stretch;
			gap: 0.5rem;
			padding: 1rem 0.5rem;
		}

		.practice {
			position: relative;
			height: 3.5rem;
			padding: 0;
			border-color: var(--main-color);
			background: color-mix(in srgb, var(--main-color) 12%, transparent);
			color: var(--main-color);
		}

		.practice:hover {
			background: color-mix(in srgb, var(--main-color) 20%, transparent);
		}

		.practice .icon {
			display: block;
			width: 1.0625rem;
			height: 1.0625rem;
		}

		.practice .label {
			display: none;
		}

		.badge {
			position: absolute;
			top: -0.375rem;
			right: -0.375rem;
			background: var(--main-color);
			color: var(--bg-color);
		}

		.icon-action {
			width: auto;
			height: 3.5rem;
			border-color: transparent;
		}

		.icon-action:hover {
			border-color: var(--sub-color);
		}

		.icon-action .icon {
			width: 1.0625rem;
			height: 1.0625rem;
		}
	}
</style>
