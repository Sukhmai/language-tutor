<script lang="ts">
	// [Video language] (o) [Native language]: flips the transcript between the
	// video's own language and the learner's. The knob points at the language
	// the transcript is currently in; the active side's label is full strength.
	import { languageEndonym } from '$lib/languages';
	import { m } from '$lib/paraglide/messages.js';
	import { transcriptMode } from '$lib/transcriptMode.svelte';

	let { originalLanguage, nativeLanguage }: { originalLanguage: string; nativeLanguage: string } =
		$props();

	const native = $derived(transcriptMode.current === 'native');
</script>

<button
	type="button"
	class="switch"
	role="switch"
	aria-checked={native}
	aria-label={m.transcriptSwitchLabel()}
	onclick={() => transcriptMode.toggle()}
>
	<span class="label" class:active={!native}>{languageEndonym(originalLanguage)}</span>
	<span class="track" aria-hidden="true"><span class="knob" class:native></span></span>
	<span class="label" class:active={native}>{languageEndonym(nativeLanguage)}</span>
</button>

<style>
	.switch {
		display: inline-flex;
		align-items: center;
		gap: 9px;
		padding: 0;
		border: none;
		background: none;
		cursor: pointer;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.switch:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.label {
		color: var(--sub-color);
	}

	.label.active {
		color: var(--text-color);
	}

	.track {
		position: relative;
		width: 30px;
		height: 17px;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-pill);
		background: var(--bg-color);
	}

	.knob {
		position: absolute;
		top: 2px;
		left: 2px;
		width: 11px;
		height: 11px;
		border-radius: 50%;
		background: var(--main-color);
		transition: left 150ms ease;
	}

	.knob.native {
		left: 15px;
	}
</style>
