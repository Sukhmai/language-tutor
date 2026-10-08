<script lang="ts">
	// The one button. Recipe = AccountPrompt's .cta / .ghost, generalised.
	// variant: primary (filled) · secondary (outlined) · ghost (text only)
	// size:    compact (default, ~31px) · touch (46px min-height, sheets/auth)
	import type { Snippet } from 'svelte';

	type Props = {
		variant?: 'primary' | 'secondary' | 'ghost';
		size?: 'compact' | 'touch';
		href?: string;
		type?: 'button' | 'submit' | 'reset';
		full?: boolean;
		class?: string;
		waiting?: boolean;
		disabled?: boolean;
		children: Snippet;
		[attr: string]: unknown;
	};

	let {
		variant = 'primary',
		size = 'compact',
		href,
		type = 'button',
		full = false,
		class: className = '',
		waiting = false,
		disabled = false,
		children,
		...rest
	}: Props = $props();
</script>

{#if href && !disabled}
	<a {href} class="btn {variant} {size} {className}" class:full class:waiting aria-busy={waiting || undefined} {...rest}>
		{#if waiting}<span class="spinner" aria-hidden="true"></span>{/if}
		{@render children()}
	</a>
{:else}
	<button
		{type}
		class="btn {variant} {size} {className}"
		class:full
		class:waiting
		disabled={disabled || undefined}
		aria-busy={waiting || undefined}
		{...rest}
	>
		{#if waiting}<span class="spinner" aria-hidden="true"></span>{/if}
		{@render children()}
	</button>
{/if}

<style>
	.btn {
		display: inline-flex;
		flex: 0 0 auto;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		margin: 0;
		padding: 0.45rem 1rem;
		border: 1px solid transparent;
		border-radius: var(--radius-sm);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		font-weight: 400;
		line-height: 1.3;
		letter-spacing: var(--tracking-control);
		text-align: center;
		text-decoration: none;
		text-transform: none;
		white-space: nowrap;
		cursor: pointer;
	}

	.touch {
		min-height: var(--control-h-touch);
		padding-block: 0;
	}

	.full {
		display: flex;
		width: 100%;
	}

	.primary {
		border-color: var(--main-color);
		background: var(--main-color);
		color: var(--bg-color);
	}

	.primary:hover,
	.primary.waiting {
		background: var(--main-hover);
	}

	.secondary {
		border-color: var(--sub-color);
		background: var(--bg-color);
		color: var(--text-color);
	}

	.secondary:hover {
		border-color: var(--main-color);
	}

	.ghost {
		padding-inline: 0.5rem;
		background: none;
		color: var(--sub-color);
	}

	.ghost:hover {
		color: var(--text-color);
	}

	.btn:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.waiting {
		cursor: progress;
	}

	.btn:disabled {
		opacity: 0.45;
		cursor: not-allowed;
	}

	/* Slotted keyboard hint, e.g. <Button><kbd>Enter</kbd> Start</Button> */
	.btn :global(kbd) {
		padding: 0 5px;
		border: 1px solid color-mix(in srgb, currentColor 40%, transparent);
		border-radius: var(--radius-xs);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
	}

	.spinner {
		width: 10px;
		height: 10px;
		border: 1.5px solid color-mix(in srgb, currentColor 35%, transparent);
		border-top-color: currentColor;
		border-radius: 50%;
		animation: btn-spin 800ms linear infinite;
	}

	@keyframes btn-spin {
		to {
			transform: rotate(360deg);
		}
	}
</style>
