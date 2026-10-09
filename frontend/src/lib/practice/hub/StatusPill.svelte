<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import type { VideoBucket } from '$lib/practice/library';

	let { bucket, label }: { bucket: VideoBucket | 'continue'; label?: string } = $props();

	const LABELS: Record<VideoBucket | 'continue', () => string> = {
		continue: m.practiceHubContinue,
		progress: m.practiceHubPillProgress,
		new: m.practiceHubPillNew,
		done: m.practiceHubPillDone,
		processing: m.practiceHubPillProcessing
	};
</script>

<span class="pill {bucket}">{label ?? LABELS[bucket]()}</span>

<style>
	.pill {
		position: absolute;
		top: var(--pill-offset, 10px);
		left: var(--pill-offset, 10px);
		padding: 2px 7px;
		border-radius: var(--radius-xs);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		font-weight: 600;
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.continue,
	.progress {
		background: var(--main-color);
		color: var(--bg-color);
	}

	.new {
		background: var(--bg-color);
		color: var(--main-color);
	}

	.done {
		background: var(--success-color);
		color: var(--bg-color);
	}

	.processing {
		background: var(--sub-alt-color);
		color: var(--sub-color);
	}
</style>
