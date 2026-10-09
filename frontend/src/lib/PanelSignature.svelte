<script lang="ts">
	import { APP_DOMAIN } from './brand';

	// The domain stamp that closes a side panel — a signature, not navigation
	// (no link, no hover). The domain, not the name: it's the string a learner
	// repeats to someone else. --sub-color is used unmixed; it is already the
	// legibility floor at this size.
</script>

<p class="panel-signature">{APP_DOMAIN}</p>

<style>
	.panel-signature {
		margin: 0;
		padding: 0.25rem 1.125rem 0.625rem;
		text-align: center;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}
</style>
