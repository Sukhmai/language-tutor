<script lang="ts">
	import { themeStore } from '$lib/theme.svelte';
	import { themes, type ThemeName } from '$lib/themes';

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

<div class="theme-switcher" bind:this={rootEl}>
	<button
		type="button"
		class="trigger"
		aria-haspopup="listbox"
		aria-expanded={open}
		onclick={toggle}
	>
		<span class="swatch" style={`background: ${themes[themeStore.current].main}`}></span>
		{themeStore.current}
	</button>
	{#if open}
		<ul class="menu" role="listbox">
			{#each Object.entries(themes) as [name, theme] (name)}
				<li>
					<button
						type="button"
						class="option"
						class:active={name === themeStore.current}
						role="option"
						aria-selected={name === themeStore.current}
						onclick={() => select(name as ThemeName)}
					>
						<span class="swatch" style={`background: ${theme.main}`}></span>
						{name}
					</button>
				</li>
			{/each}
		</ul>
	{/if}
</div>

<style>
	.theme-switcher {
		position: fixed;
		top: 1rem;
		right: 1rem;
		z-index: 20;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}

	.trigger {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		padding: 0.35rem 0.6rem;
		cursor: pointer;
	}

	.swatch {
		display: inline-block;
		width: 0.65rem;
		height: 0.65rem;
		border-radius: 50%;
		flex-shrink: 0;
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
		border-radius: 4px;
		box-shadow: 0 8px 24px rgba(0, 0, 0, 0.35);
	}

	.option {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		width: 100%;
		background: none;
		border: none;
		border-radius: 3px;
		padding: 0.35rem 0.5rem;
		color: var(--text-color);
		text-align: left;
		text-transform: uppercase;
		letter-spacing: 0.04em;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		cursor: pointer;
		white-space: nowrap;
	}

	.option:hover,
	.option.active {
		background: color-mix(in srgb, var(--main-color) 20%, transparent);
		color: var(--main-color);
	}
</style>
