<script lang="ts">
	let {
		recording,
		disabled = false,
		label,
		onclick
	}: { recording: boolean; disabled?: boolean; label: string; onclick: () => void } = $props();
</script>

<button
	type="button"
	class="recbtn"
	class:on={recording}
	{disabled}
	aria-pressed={recording}
	aria-label={label}
	{onclick}
>
	{recording ? '■' : '●'}
</button>

<style>
	.recbtn {
		display: flex;
		align-items: center;
		justify-content: center;
		flex: none;
		width: 64px;
		height: 64px;
		border-radius: var(--radius-pill);
		border: 1px solid var(--tier-learning);
		background: color-mix(in srgb, var(--tier-learning) 12%, transparent);
		color: var(--tier-learning);
		font-family: var(--font-mono);
		font-size: var(--text-title-sm);
		cursor: pointer;
	}

	.recbtn:disabled {
		opacity: 0.55;
		cursor: wait;
	}

	.recbtn.on {
		background: var(--tier-learning);
		color: var(--bg-color);
		animation: rec-pulse 1.4s ease-in-out infinite;
	}

	.recbtn:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	@keyframes rec-pulse {
		0% {
			transform: scale(1);
		}
		50% {
			transform: scale(1.06);
		}
		100% {
			transform: scale(1);
		}
	}
</style>
