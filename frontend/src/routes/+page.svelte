<script lang="ts">
	import BrandLockup from '$lib/BrandLockup.svelte';
	import PosChip from '$lib/PosChip.svelte';
	import ExcerptTrack from '$lib/practice/hub/ExcerptTrack.svelte';
	import type { LibraryExcerpt } from '$lib/practice/library';
	import { APP_NAME, SITE_URL } from '$lib/brand';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';

	// The headline's parenthesised aside is dimmed. Splitting on the parens
	// (rather than three messages) keeps word order up to each translation.
	const headline = $derived(m.homeHeadline().split(/(\(.*?\))/).filter(Boolean));

	// Decorative sample for the video card's excerpt strip (aria-hidden below).
	const DURATION = 760_000;
	const sample: LibraryExcerpt[] = (['done', 'done', 'active', 'next', 'later', 'later'] as const).map((state, i) => ({
		index: i + 1,
		tokenStart: i * 100,
		tokenEnd: i * 100 + 99,
		startMillis: Math.round((i * DURATION) / 6),
		endMillis: Math.round(((i + 1) * DURATION) / 6),
		hasAudio: true,
		firstLine: '',
		state,
		answered: state === 'active' ? 4 : undefined
	}));

	const description = m.homeDescription();
	const structuredData = $derived(
		JSON.stringify({
			'@context': 'https://schema.org',
			'@type': 'WebApplication',
			name: APP_NAME,
			url: SITE_URL,
			description,
			applicationCategory: 'EducationalApplication',
			operatingSystem: 'Any',
			inLanguage: getLocale()
		}).replace(/</g, '\\u003c')
	);
</script>

<svelte:head>
	<title>{APP_NAME}</title>
	<meta name="description" content={description} />
	<link rel="canonical" href={`${SITE_URL}/`} />
	<meta property="og:title" content={APP_NAME} />
	<meta property="og:description" content={description} />
	{@html `<script type="application/ld+json">${structuredData}</script>`}
</svelte:head>

<div class="page">
	<header>
		<BrandLockup size={20} wordmarkSize="1.125rem" gap="0.5rem" glyph="var(--bg-color)" />
	</header>

	<main>
		<h1>
			{#each headline as part, i (i)}{#if part.startsWith('(')}<span class="aside">{part}</span>{:else}{part}{/if}{/each}
		</h1>

		<div class="grid">
			<a class="card" href="/read">
				<div class="image video" aria-hidden="true">
					<div class="frame">
						<span class="play"></span>
						<span class="duration">12:40</span>
					</div>
					<div class="transcript" lang="es">
						<p class="line">Siempre quiero <span class="hit">llevar</span> <PosChip pos="VERB" /> un libro.</p>
						<p class="line next">Me gusta leer en el tren.</p>
					</div>
					<ExcerptTrack excerpts={sample} durationMillis={DURATION} height={8} />
				</div>
				<div class="foot">
					<span class="label">{m.homeCardVideo()}</span>
					<span class="arrow" aria-hidden="true">→</span>
				</div>
			</a>

			<a class="card" href="/practice/storm">
				<div class="image storm" aria-hidden="true">
					<div class="storm-row">
						<span class="clock">3:00</span>
						<span class="zero">0</span>
					</div>
					<p class="prompt">llevar</p>
					<div class="streak">
						<div class="bar"><i></i></div>
						<div class="levels">
							<span class="level reached">+3s</span>
							<span class="level">+5s</span>
							<span class="level">+7s</span>
							<span class="level">+10s</span>
						</div>
					</div>
				</div>
				<div class="foot">
					<span class="label">{m.homeCardStorm()}</span>
					<span class="arrow" aria-hidden="true">→</span>
				</div>
			</a>
		</div>
	</main>
</div>

<style>
	.page {
		/* Handoff sizes with no matching token; declared once, used via var(). */
		--text-home-headline: clamp(1.75rem, 4.5vw, 2.75rem);
		--text-home-prompt: 2.125rem;
		--text-home-clock: var(--text-hero);
		display: flex;
		flex-direction: column;
		min-height: 100vh;
		background: var(--bg-color);
		color: var(--text-color);
	}

	header {
		padding: 22px clamp(16px, 4vw, 44px);
	}

	main {
		display: flex;
		flex: 1;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: clamp(24px, 5vh, 44px);
		padding: 0 clamp(16px, 4vw, 44px) 10vh;
	}

	h1 {
		width: 100%;
		max-width: 880px;
		margin: 0;
		text-align: left;
		font-family: var(--font-display);
		font-weight: 400;
		font-size: var(--text-home-headline);
		letter-spacing: var(--tracking-display);
		line-height: 1.15;
		text-wrap: balance;
	}

	.aside {
		color: var(--sub-color);
	}

	.grid {
		display: grid;
		width: 100%;
		max-width: 880px;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 320px), 1fr));
		gap: 20px;
	}

	.card {
		display: flex;
		flex-direction: column;
		min-width: 0;
		overflow: hidden;
		border: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		color: var(--text-color);
		text-decoration: none;
		transition: border-color 150ms ease;
	}

	.card:hover {
		border-color: var(--main-color);
		color: var(--text-color);
	}

	.card:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.image {
		position: relative;
		aspect-ratio: 4 / 3;
	}

	.video {
		--track-later: color-mix(in srgb, var(--bg-color) 80%, transparent);
		display: flex;
		flex-direction: column;
		background: var(--bg-color);
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
	}

	/* A stand-in video frame: dark ground with a play mark. */
	.frame {
		position: relative;
		flex: 1 1 55%;
		min-height: 0;
		background: color-mix(in srgb, var(--text-color) 82%, var(--bg-color));
	}

	.play {
		position: absolute;
		top: 50%;
		left: 50%;
		border-style: solid;
		border-width: 11px 0 11px 18px;
		border-color: transparent transparent transparent var(--bg-color);
		transform: translate(-30%, -50%);
		opacity: 0.85;
	}

	.duration {
		position: absolute;
		right: 10px;
		bottom: 10px;
		padding: 2px 6px;
		border-radius: var(--radius-xs);
		background: var(--bg-color);
		color: var(--text-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
	}

	.transcript {
		display: flex;
		flex: 1 1 45%;
		flex-direction: column;
		justify-content: center;
		gap: 4px;
		padding: 10px 18px 16px;
		background: var(--sub-alt-color);
	}

	.line {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body);
		line-height: 1.4;
	}

	.line.next {
		color: var(--sub-color);
	}

	.hit {
		font-style: italic;
		border-bottom: 1px dashed var(--main-color);
		background: color-mix(in srgb, var(--main-color) 12%, transparent);
	}

	.storm {
		display: flex;
		flex-direction: column;
		justify-content: center;
		gap: 22px;
		padding: 0 clamp(20px, 9%, 40px);
		background: var(--sub-alt-color);
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
	}

	.storm-row {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
	}

	.clock {
		font-family: var(--font-display);
		font-size: var(--text-home-clock);
		font-variant-numeric: tabular-nums;
		line-height: 1;
	}

	.zero {
		font-family: var(--font-mono);
		font-size: var(--text-body-md);
		color: color-mix(in srgb, var(--sub-color) 60%, var(--sub-alt-color));
	}

	.prompt {
		margin: 0;
		text-align: center;
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-home-prompt);
	}

	.streak {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	.bar {
		height: 6px;
		border-radius: var(--radius-xs);
		background: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
	}

	.bar i {
		display: block;
		width: 60%;
		height: 100%;
		border-radius: var(--radius-xs);
		background: var(--success-color);
	}

	.levels {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 3px;
	}

	.level {
		padding: 3px 0;
		text-align: center;
		border: 1px solid color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
		border-radius: var(--radius-xs);
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.level.reached {
		color: var(--bg-color);
		background: var(--success-color);
		border-color: var(--success-color);
	}

	.foot {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		padding: 18px 20px;
	}

	.label {
		font-family: var(--font-display);
		font-weight: 400;
		font-size: var(--text-title-md);
		letter-spacing: var(--tracking-display);
		line-height: 1.1;
		color: var(--text-color);
	}

	.arrow {
		font-family: var(--font-mono);
		font-size: var(--text-body-md);
		color: var(--sub-color);
	}

	/* Phone: both cards must fit one screen without scrolling, so the image
	   areas go wide and short and the storm miniature tightens up. */
	@media (max-width: 700px) {
		.page {
			--text-home-clock: 2.25rem;
			--text-home-prompt: 1.5rem;
		}

		main {
			gap: 20px;
			padding-bottom: 24px;
			justify-content: flex-start;
		}

		.grid {
			gap: 14px;
		}

		.image {
			aspect-ratio: 2.4 / 1;
		}

		.storm {
			gap: 8px;
		}

		.foot {
			padding: 12px 16px;
		}

		/* Short image: frame beside the transcript instead of above it. */
		.video {
			flex-direction: row;
		}

		.frame {
			flex: 0 0 40%;
		}

		.transcript {
			flex: 1 1 auto;
			padding: 8px 12px 14px;
		}

		.line {
			font-size: var(--text-body-sm);
		}
	}
</style>
