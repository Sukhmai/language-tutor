<script lang="ts">
	import {
		ProcessingStepStatus,
		type ProcessingStep
	} from '$lib/gen/text/v1/text_pb';
	import { m } from '$lib/paraglide/messages.js';
	import { isPipelineComplete } from '$lib/textReport';

	let { steps }: { steps: ProcessingStep[] } = $props();

	const complete = $derived(isPipelineComplete(steps));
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
			case 'align':
				return m.processingStepAlign();
			case 'excerpts':
				return m.processingStepExcerpts();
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

<ol
	class="checklist"
	aria-live="polite"
	aria-label={complete ? m.processingComplete() : m.processingInProgress()}
>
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

<style>
	/* Presentational only -- the caller owns the container. This used to be a
	   position: fixed card offset by calc(max(250px, 15vw) + 5rem) to dodge
	   the sidebar; that coupling is exactly what the study panel removes. */
	.checklist {
		position: relative;
		list-style: none;
		margin: 0;
		padding: 0;
		font-family: var(--font-mono);
		color: var(--sub-color);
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
		font-size: var(--text-label-md);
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
		font-size: var(--text-body-sm);
		letter-spacing: 0;
		line-height: 1.2;
	}

	.step-status {
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}
</style>
