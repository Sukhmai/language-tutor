<script lang="ts">
	import { themeStore } from '$lib/theme.svelte';
	import { themeNames, type ThemeName } from '$lib/themes';

	// Where this is rendered. 'panel' is the study panel's settings footer,
	// which sits at the bottom of the viewport and wants quieter chrome: the
	// menu has to open upward or it lands offscreen, and a bordered button
	// would compete with the action strip above it. One prop rather than
	// separate direction/compact flags because there is only one real
	// question here -- which of the two homes is this in.
	let { variant = 'toolbar' }: { variant?: 'toolbar' | 'panel' } = $props();

	let open = $state(false);
	let rootEl: HTMLDivElement | undefined = $state();

	function toggle() {
		open = !open;
	}

	function select(name: ThemeName) {
		themeStore.set(name);
		open = false;
	}

	function onWindowClick(event: MouseEvent) {
		if (open && rootEl && !rootEl.contains(event.target as Node)) {
			open = false;
		}
	}

	function onKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') open = false;
	}
</script>

<svelte:window onclick={onWindowClick} onkeydown={onKeydown} />

<div class="theme-switcher" class:panel={variant === 'panel'} bind:this={rootEl}>
	<button
		type="button"
		class="trigger"
		aria-haspopup="listbox"
		aria-expanded={open}
		onclick={toggle}
	>
		<span class="swatch" data-theme={themeStore.current}></span>
		{themeStore.current}
	</button>
	{#if open}
		<ul class="menu" role="listbox">
			{#each themeNames as name (name)}
				<li>
					<button
						type="button"
						class="option"
						class:active={name === themeStore.current}
						role="option"
						aria-selected={name === themeStore.current}
						onclick={() => select(name)}
					>
						<span class="swatch" data-theme={name}></span>
						{name}
					</button>
				</li>
			{/each}
		</ul>
	{/if}
</div>

<style>
	.theme-switcher {
		position: relative;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.trigger {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		padding: 0.35rem 0.6rem;
		cursor: pointer;
	}

	.swatch {
		display: inline-block;
		width: 0.65rem;
		height: 0.65rem;
		border-radius: 50%;
		flex-shrink: 0;
		background: var(--main-color);
	}

	.menu {
		position: absolute;
		top: calc(100% + 0.35rem);
		right: 0;
		margin: 0;
		padding: 0.25rem;
		list-style: none;
		min-width: 100%;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		box-shadow: var(--elev-popover);
	}

	.option {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		width: 100%;
		background: none;
		border: none;
		border-radius: var(--radius-xs);
		padding: 0.35rem 0.5rem;
		color: var(--text-color);
		text-align: left;
		text-transform: uppercase;
		letter-spacing: var(--tracking-label);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		cursor: pointer;
		white-space: nowrap;
	}

	.option:hover,
	.option.active {
		background: color-mix(in srgb, var(--main-color) 20%, transparent);
		color: var(--main-color);
	}

	.panel {
		font-size: var(--text-label-sm);
	}

	.panel .trigger {
		padding: 0.2rem 0.15rem;
		border-color: transparent;
		background: none;
		color: var(--sub-color);
		transition: color 150ms ease;
	}

	.panel .trigger:hover {
		color: var(--main-color);
	}

	/* right: 0 is kept deliberately. The menu is wider than the gap to the
	   panel's right edge, so it overhangs left onto the reading column --
	   ordinary popover behaviour, and what it already does against the
	   viewport in the toolbar. Anchoring left instead would push it off the
	   right edge of the screen, which is the failure that actually breaks it. */
	.panel .menu {
		top: auto;
		bottom: calc(100% + 0.35rem);
	}
</style>
