<script lang="ts">
	import { captureAnalytics } from '$lib/analytics';
	import { activeCourse } from '$lib/course';
	import { m } from '$lib/paraglide/messages.js';

	function trackClick() {
		captureAnalytics('feedback link clicked', {
			language: activeCourse().language,
			source: 'desktop_menu'
		});
	}
</script>

<div class="feedback-menu">
	<a
		href="https://www.reddit.com/r/amaristudy/submit?title=Feedback%3A&selftext=true&text=Feedback+on+Amari%3A%0A%0A"
		target="_blank"
		rel="noopener noreferrer"
		onclick={trackClick}
	>{m.feedbackLabel()}</a>
</div>

<style>
	.feedback-menu {
		position: relative;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	a {
		padding: 0.2rem 0.15rem;
		border: none;
		background: none;
		color: var(--sub-color);
		font: inherit;
		letter-spacing: inherit;
		text-decoration: none;
		text-transform: inherit;
		cursor: pointer;
		transition: color 150ms ease;
	}

	a:hover,
	a:focus-visible {
		color: var(--main-color);
	}

	a:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	@media (prefers-reduced-motion: reduce) {
		a {
			transition: none;
		}
	}
</style>
