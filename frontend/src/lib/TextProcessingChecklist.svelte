<script lang="ts">
	import {
		ProcessingStepStatus,
		type ProcessingStep
	} from '$lib/gen/text/v1/text_pb';
	import { m } from '$lib/paraglide/messages.js';

	let { steps }: { steps: ProcessingStep[] } = $props();

	const complete = $derived(
		steps.length > 0 &&
		steps.every(
			(step) =>
				step.status === ProcessingStepStatus.COMPLETE ||
				step.status === ProcessingStepStatus.SKIPPED
		)
	);
	const visibleSteps = $derived(
		steps.filter((step) => step.status !== ProcessingStepStatus.SKIPPED)
	);

	function label(key: string) {
		switch (key) {
			case 'download_audio':
				return m.processingStepDownloadAudio();
			case 'transcribe':
				return m.processingStepTranscribe();
			case 'download':
				return m.processingStepDownload();
			case 'format':
				return m.processingStepFormat();
			case 'analyze':
				return m.processingStepAnalyze();
			case 'translate':
				return m.processingStepTranslate();
			default:
				return key;
		}
	}

	function statusLabel(status: ProcessingStepStatus) {
		switch (status) {
			case ProcessingStepStatus.COMPLETE:
				return m.processingStatusComplete();
			case ProcessingStepStatus.IN_PROGRESS:
				return m.processingStatusInProgress();
			case ProcessingStepStatus.SKIPPED:
				return m.processingStatusSkipped();
			default:
				return m.processingStatusPending();
		}
	}
</script>

<aside
	class="pipeline"
	class:complete
	aria-label={complete ? m.processingComplete() : m.processingInProgress()}
>
	<ol class="checklist" aria-live="polite">
		{#each visibleSteps as step, i (step.key)}
			<li
				class="checklist-row"
				class:active={step.status === ProcessingStepStatus.IN_PROGRESS}
				class:completed={step.status === ProcessingStepStatus.COMPLETE}
				class:skipped={step.status === ProcessingStepStatus.SKIPPED}
			>
				<span class="step-number" aria-hidden="true">{i + 1}</span>
				<span class="step-copy">
					<span class="step-name">{label(step.key)}</span>
					<span class="step-status">{statusLabel(step.status)}</span>
				</span>
			</li>
		{/each}
	</ol>
</aside>

<style>
	.pipeline {
		position: fixed;
		z-index: 15;
		/* Match the main passage/video's 4rem top padding so the checklist
		   starts alongside the content it describes. */
		top: 4rem;
		/* Keep the floating checklist in the content gutter, not over the
		   history sidebar. The sidebar is 15vw wide with a 250px minimum. */
		left: calc(max(250px, 15vw) + 5rem);
		width: min(18rem, calc(100vw - 2rem));
		padding: 0.85rem 0.9rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 72%, transparent);
		border-radius: 0.35rem;
		background: color-mix(in srgb, var(--sub-alt-color) 94%, var(--bg-color));
		box-shadow: 0 0.75rem 2rem rgba(0, 0, 0, 0.22);
		font-family: var(--font-mono);
		color: var(--sub-color);
	}

	.pipeline.complete {
		border-color: color-mix(in srgb, var(--main-color) 62%, transparent);
	}

	.checklist {
		position: relative;
		list-style: none;
		margin: 0;
		padding: 0;
	}

	.checklist::before {
		position: absolute;
		top: 0.8rem;
		bottom: 0.8rem;
		left: 0.72rem;
		width: 1px;
		background: color-mix(in srgb, var(--sub-color) 42%, transparent);
		content: '';
	}

	.checklist-row {
		position: relative;
		display: grid;
		grid-template-columns: 1.45rem 1fr;
		align-items: center;
		gap: 0.7rem;
		min-height: 2.75rem;
		color: var(--sub-color);
	}

	.checklist-row.active,
	.checklist-row.completed {
		color: var(--main-color);
	}

	.checklist-row.skipped {
		opacity: 0.5;
	}

	.step-number {
		position: relative;
		z-index: 1;
		display: grid;
		width: 1.45rem;
		height: 1.45rem;
		place-items: center;
		border: 1px solid currentColor;
		border-radius: 50%;
		background: var(--sub-alt-color);
		font-size: 0.68rem;
		line-height: 1;
	}

	.checklist-row.active .step-number {
		box-shadow: 0 0 0 3px color-mix(in srgb, var(--main-color) 17%, transparent);
	}

	.step-copy {
		display: flex;
		min-width: 0;
		flex-direction: column;
		gap: 0.12rem;
	}

	.step-name {
		font-family: var(--font-body);
		font-size: 0.82rem;
		letter-spacing: 0;
		line-height: 1.2;
	}

	.step-status {
		font-size: 0.58rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}

	@media (max-width: 52rem) {
		.pipeline {
			top: auto;
			bottom: 0.85rem;
			left: 0.85rem;
			width: min(18rem, calc(100vw - 1.7rem));
			transform: none;
		}
	}
</style>
