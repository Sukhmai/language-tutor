<script lang="ts">
	// Assessment fill meter. A tall tube whose y-axis is CEFR bands of equal
	// height; the solid fill rises to the *low* end of the likely range and a
	// soft gradient carries it up to the *high* end, so the blur is the
	// uncertainty and it narrows as answers accumulate.
	import { untrack } from 'svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';
	import { bandIndex, buildBands, pos01, shortCount, type CefrMarker } from '$lib/cefrScale';

	type Props = {
		/** null until the first estimate arrives */
		estimate: number | null;
		low: number;
		high: number;
		markers: CefrMarker[];
		/** pseudowords claimed so far; an increase shakes the tube */
		fakeClaims: number;
	};

	let { estimate, low, high, markers, fakeClaims }: Props = $props();

	const HEIGHT = 400;
	const locale = getLocale();

	// CEFR codes are international, so the pre-level label isn't localized here: a
	// translated "Antes de A1" would not fit the narrow label gutter.
	const bands = $derived(buildBands(markers, markers[0] ? `Pre-${markers[0].level}` : ''));
	const levelIndex = $derived(estimate === null ? -1 : bandIndex(bands, estimate));
	const levelName = $derived(levelIndex >= 0 ? bands[levelIndex].level : '');

	const y = (words: number) => HEIGHT * (1 - pos01(bands, words));
	const lowPx = $derived(estimate === null ? 0 : HEIGHT - y(low));
	const fuzzPx = $derived(estimate === null ? 0 : Math.max(2, y(low) - y(high)));
	const format = (n: number) => Math.round(n).toLocaleString(locale);

	// Delta float, level-up pop and shake are all driven by the estimate
	// changing, so they land when the server's new number does rather than on
	// the tap itself.
	let floater = $state<{ id: number; text: string; tone: 'up' | 'down' | 'flat' | 'fake' } | null>(null);
	let levelUp = $state<{ id: number; level: string } | null>(null);
	let tube: HTMLElement | undefined = $state();
	let seen = { estimate: null as number | null, level: -1, fake: 0, id: 0 };

	$effect(() => {
		const next = estimate;
		const level = levelIndex;
		const fake = fakeClaims;
		untrack(() => {
			const previous = seen.estimate;
			if (next !== null && previous !== null) {
				seen.id += 1;
				if (fake > seen.fake) {
					floater = { id: seen.id, text: m.assessmentFakeDelta(), tone: 'fake' };
					shake();
				} else {
					const delta = Math.round(next - previous);
					floater = {
						id: seen.id,
						text: delta === 0 ? '±0' : `${delta > 0 ? '+' : '−'}${format(Math.abs(delta))}`,
						tone: delta === 0 ? 'flat' : delta > 0 ? 'up' : 'down'
					};
				}
				if (level > seen.level && seen.level >= 0) {
					levelUp = { id: seen.id, level: bands[level].level };
				}
			}
			seen = { ...seen, estimate: next, level: next === null ? seen.level : level, fake };
		});
	});

	function shake() {
		if (!tube || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
		tube.animate(
			[
				{ transform: 'translateX(0)' },
				{ transform: 'translateX(-4px)', offset: 0.2 },
				{ transform: 'translateX(4px)', offset: 0.4 },
				{ transform: 'translateX(-3px)', offset: 0.6 },
				{ transform: 'translateX(2px)', offset: 0.8 },
				{ transform: 'translateX(0)' }
			],
			{ duration: 420, easing: 'ease-out' }
		);
	}
</script>

<div class="meter" role="img" aria-label={m.assessmentMeterLabel()}>
	<div class="header">
		<Eyebrow>{m.assessmentYourEstimate()}</Eyebrow>
		<span class="value-row">
			<span class="value">{estimate === null ? '—' : `≈ ${format(estimate)}`}</span>
			{#if levelName}<span class="badge">{levelName}</span>{/if}
		</span>
		{#key levelUp?.id}
			{#if levelUp}
				<span class="level-up">▲ {m.assessmentLevelUp({ level: levelUp.level })}</span>
			{/if}
		{/key}
	</div>

	<div class="scale" style:height="{HEIGHT}px">
		{#each bands as band, i (i)}
			<span class="level" class:reached={i <= levelIndex} style:top="{HEIGHT * (1 - (i + 0.5) / bands.length)}px">
				{band.level}
			</span>
			<span class="tick" style:top="{HEIGHT * (1 - (i + 1) / bands.length)}px"></span>
		{/each}

		<div class="tube" bind:this={tube}>
			{#each bands as _, i (i)}
				<span class="band-line" style:top="{HEIGHT * (1 - (i + 1) / bands.length)}px"></span>
			{/each}
			<div class="body" style:height="{lowPx}px"></div>
			<div class="blur" style:bottom="{lowPx}px" style:height="{fuzzPx}px"></div>
		</div>

		{#if estimate !== null}
			<span class="readout estimate" style:top="{y(estimate)}px">◂ {format(estimate)}</span>
			<span class="readout bound" style:top="{y(high)}px">{shortCount(high)}</span>
			<span class="readout bound" style:top="{y(low)}px">{shortCount(low)}</span>
			{#key floater?.id}
				{#if floater}
					<div class="floater-anchor" style:top="{y(estimate)}px">
						<span class="floater {floater.tone}">{floater.text}</span>
					</div>
				{/if}
			{/key}
		{/if}
	</div>
</div>

<style>
	.meter {
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}

	.header {
		position: relative;
		display: flex;
		flex-direction: column;
		gap: 0.35rem;
		min-width: 210px;
	}

	.value-row {
		display: flex;
		align-items: center;
		gap: 0.55rem;
	}

	.value {
		font-family: var(--font-display);
		font-size: var(--text-title-lg);
		line-height: 1;
		color: var(--text-color);
		font-variant-numeric: tabular-nums;
	}

	.badge,
	.level-up {
		display: inline-flex;
		align-items: center;
		border-radius: var(--radius-xs);
		background: var(--label-number);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-weight: 600;
	}

	.badge {
		height: 1.35rem;
		padding: 0 0.45rem;
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-control);
	}

	.level-up {
		position: absolute;
		top: -0.4rem;
		right: 0;
		padding: 0.3rem 0.55rem;
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		box-shadow: var(--elev-popover);
		animation: pqPopOut 2.4s ease-out forwards;
	}

	.scale {
		position: relative;
		width: 230px;
	}

	.level {
		position: absolute;
		left: 0;
		transform: translateY(-50%);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		font-weight: 600;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
		transition: color 400ms ease;
	}

	.level.reached {
		color: var(--label-number);
	}

	.tick {
		position: absolute;
		left: 52px;
		width: 6px;
		height: 1px;
		background: color-mix(in srgb, var(--sub-color) 50%, transparent);
	}

	.tube {
		position: absolute;
		top: 0;
		left: 58px;
		width: 64px;
		height: 100%;
		box-sizing: border-box;
		overflow: hidden;
		border: 1px solid color-mix(in srgb, var(--sub-color) 60%, transparent);
		border-radius: var(--radius-sm);
		background: var(--sub-alt-color);
	}

	.band-line {
		position: absolute;
		left: 0;
		right: 0;
		height: 0;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 22%, transparent);
	}

	/* Flat colour on purpose: no sheen, surface highlight or glow. */
	.body,
	.blur {
		position: absolute;
		left: 0;
		right: 0;
	}

	.body {
		bottom: 0;
		background: var(--label-number);
		transition: height 800ms cubic-bezier(0.34, 1.3, 0.64, 1);
	}

	.blur {
		background: linear-gradient(to top, var(--label-number), transparent);
		transition:
			bottom 800ms cubic-bezier(0.34, 1.3, 0.64, 1),
			height 800ms ease-out;
	}

	.readout {
		position: absolute;
		left: 130px;
		transform: translateY(-50%);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		white-space: nowrap;
	}

	.estimate {
		display: flex;
		color: var(--text-color);
		transition: top 900ms cubic-bezier(0.34, 1.45, 0.64, 1);
	}

	.bound {
		color: var(--sub-color);
		transition: top 700ms ease-out;
	}

	.floater-anchor {
		position: absolute;
		left: 2px;
		width: 48px;
		height: 0;
		transition: top 900ms ease-out;
	}

	.floater {
		position: absolute;
		top: -8px;
		right: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		font-weight: 600;
		white-space: nowrap;
		animation: pqFloat 1.3s ease-out forwards;
	}

	.floater.up {
		color: var(--label-number);
	}

	.floater.down,
	.floater.fake {
		color: var(--error-color);
	}

	.floater.flat {
		color: var(--sub-color);
	}

	@keyframes pqFloat {
		0% {
			opacity: 0;
			transform: translate(0, 4px);
		}
		15% {
			opacity: 1;
		}
		100% {
			opacity: 0;
			transform: translate(0, -34px);
		}
	}

	@keyframes pqPopOut {
		0% {
			opacity: 0;
			transform: scale(0.6);
		}
		12% {
			opacity: 1;
			transform: scale(1.08);
		}
		20% {
			transform: scale(1);
		}
		80% {
			opacity: 1;
		}
		100% {
			opacity: 0;
		}
	}
</style>
