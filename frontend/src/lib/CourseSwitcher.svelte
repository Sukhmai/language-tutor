<script lang="ts">
	// The rail lockup, extended with the active course: "amari / Spanish ▾".
	// The course is a workspace-level scope (texts, vocab, practice all follow
	// it), so it's named and switched here rather than on any one page.
	//
	// Mark + wordmark are BrandLockup's, unchanged. With a single supported
	// course the name is a plain label -- no chevron, nothing to open.
	// Menu behaviour mirrors ThemeSwitcher (outside click / Escape close),
	// plus listbox keyboard handling since this is a primary control.

	import BrandLockup from './BrandLockup.svelte';
	import CourseMark from './CourseMark.svelte';
	import { courseKey, sameCourse, type Course, type CourseState } from './course';
	import { switchCourse } from './courseSwitch';
	import { languageDisplayName } from './languages';
	import { m } from './paraglide/messages.js';
	import { getLocale } from './paraglide/runtime.js';
	import { tick } from 'svelte';

	let { course }: { course: CourseState } = $props();

	const locale = getLocale();
	const multiple = $derived(course.courses.length > 1);
	const activeLabel = $derived(languageDisplayName(course.active.language, locale));

	let open = $state(false);
	let pending = $state(false);
	let failed = $state(false);
	let rootEl: HTMLDivElement | undefined = $state();
	let triggerEl: HTMLButtonElement | undefined = $state();
	let menuEl: HTMLUListElement | undefined = $state();

	function options(): HTMLButtonElement[] {
		return menuEl ? Array.from(menuEl.querySelectorAll<HTMLButtonElement>('[role="option"]')) : [];
	}

	async function openMenu() {
		open = true;
		failed = false;
		await tick();
		const list = options();
		const activeIndex = course.courses.findIndex((c) => sameCourse(c, course.active));
		list[Math.max(activeIndex, 0)]?.focus();
	}

	function closeMenu(restoreFocus: boolean) {
		if (!open) return;
		open = false;
		if (restoreFocus) triggerEl?.focus();
	}

	function toggle() {
		if (open) closeMenu(false);
		else void openMenu();
	}

	async function select(next: Course) {
		if (pending) return;
		if (sameCourse(next, course.active)) {
			closeMenu(true);
			return;
		}
		pending = true;
		const ok = await switchCourse(course.active, next, 'lockup');
		pending = false;
		if (ok) closeMenu(true);
		else failed = true;
	}

	function onMenuKeydown(event: KeyboardEvent) {
		const list = options();
		const current = list.indexOf(document.activeElement as HTMLButtonElement);
		let next = -1;
		switch (event.key) {
			case 'ArrowDown':
				next = (current + 1) % list.length;
				break;
			case 'ArrowUp':
				next = (current - 1 + list.length) % list.length;
				break;
			case 'Home':
				next = 0;
				break;
			case 'End':
				next = list.length - 1;
				break;
			case 'Tab':
				closeMenu(false);
				return;
			default:
				return;
		}
		event.preventDefault();
		list[next]?.focus();
	}

	function onWindowClick(event: MouseEvent) {
		if (open && rootEl && !rootEl.contains(event.target as Node)) closeMenu(false);
	}

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && open) closeMenu(true);
	}
</script>

<svelte:window onclick={onWindowClick} onkeydown={onWindowKeydown} />

<div class="course-lockup" bind:this={rootEl}>
	<div class="row">
		<BrandLockup size={20} wordmarkSize="1.125rem" gap="0.5rem" glyph="var(--sub-alt-color)" />
		<span class="sep" aria-hidden="true">/</span>
		{#if multiple}
			<button
				bind:this={triggerEl}
				type="button"
				class="trigger"
				aria-haspopup="listbox"
				aria-expanded={open}
				aria-label={m.courseTriggerLabel({ language: activeLabel })}
				onclick={toggle}
			>
				<span class="name">{activeLabel}</span>
				<span class="chevron" aria-hidden="true">▾</span>
			</button>
		{:else}
			<span class="name static">{activeLabel}</span>
		{/if}
	</div>

	{#if open}
		<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
		<ul
			bind:this={menuEl}
			class="menu"
			role="listbox"
			aria-label={m.courseListLabel()}
			aria-busy={pending}
			onkeydown={onMenuKeydown}
		>
			{#each course.courses as c (courseKey(c))}
				{@const active = sameCourse(c, course.active)}
				<li role="presentation">
					<button
						type="button"
						class="option"
						class:active
						role="option"
						aria-selected={active}
						disabled={pending}
						onclick={() => select(c)}
					>
						<CourseMark code={c.language} />
						<span class="text">
							<span class="option-name">{languageDisplayName(c.language, locale)}</span>
							<span class="direction">
								{m.courseFromLanguage({ language: languageDisplayName(c.targetLanguage, locale) })}
							</span>
						</span>
						{#if active}<span class="dot" aria-hidden="true"></span>{/if}
					</button>
				</li>
			{/each}
			{#if failed}
				<li class="error" role="presentation">
					<span role="alert">{m.courseSwitchFailed()}</span>
				</li>
			{/if}
		</ul>
	{/if}
</div>

<style>
	/* The menu hangs off this box rather than the rail, so the component
	   works in every rail that hosts it. Offsets below are relative to the
	   rails' content box (1.5rem left / 1rem right padding). */
	.course-lockup {
		position: relative;
	}

	.row {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		min-width: 0;
	}

	.sep {
		font-family: var(--font-display);
		font-size: var(--text-title-sm);
		line-height: 1;
		color: var(--sub-color);
		transform: translateY(-0.1em);
	}

	.name {
		font-family: var(--font-display);
		font-style: italic;
		font-weight: 500;
		font-size: var(--text-title-sm);
		line-height: 1;
		color: var(--text-color);
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		/* Italic Fraunces overhangs its advance box (and line-height: 1
		   crops ascenders), so the ellipsis clip would shave the glyphs. Pad
		   the clip box out to the ink, and cancel the padding with margins so
		   layout doesn't move. */
		padding: 0.12em 0.14em 0.12em 0.08em;
		margin: -0.12em -0.14em -0.12em -0.08em;
		/* optical alignment against the wordmark's x-height */
		transform: translateY(-0.08em);
	}

	.trigger {
		display: flex;
		align-items: center;
		gap: 5px;
		min-width: 0;
		/* grow the hit area without shifting the row */
		margin: -4px 0 -4px -3px;
		padding: 4px 6px 4px 3px;
		border: none;
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--bg-color) 60%, transparent);
		color: var(--text-color);
		cursor: pointer;
	}

	.trigger:hover,
	.trigger[aria-expanded='true'] {
		background: color-mix(in srgb, var(--bg-color) 80%, transparent);
	}

	.trigger:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.chevron {
		flex: none;
		font-family: var(--font-mono);
		font-style: normal;
		font-size: var(--text-label-sm);
		color: var(--main-color);
	}

	.menu {
		position: absolute;
		top: calc(100% + 10px);
		left: -8px;
		right: -4px;
		z-index: 5;
		margin: 0;
		padding: 4px;
		list-style: none;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		box-shadow: var(--elev-popover);
	}

	.option {
		display: flex;
		align-items: center;
		gap: 10px;
		width: 100%;
		padding: 7px 9px;
		border: none;
		border-radius: var(--radius-xs);
		background: none;
		color: var(--text-color);
		text-align: left;
		cursor: pointer;
	}

	.option:hover,
	.option.active {
		background: color-mix(in srgb, var(--main-color) 20%, transparent);
	}

	.option:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.option:disabled {
		cursor: progress;
	}

	.text {
		flex: 1;
		display: flex;
		flex-direction: column;
		gap: 2px;
		min-width: 0;
	}

	.option-name {
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		color: var(--text-color);
	}

	.direction {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.option.active .direction {
		color: var(--main-color);
	}

	.dot {
		flex: none;
		width: 6px;
		height: 6px;
		border-radius: 50%;
		background: var(--main-color);
	}

	.error {
		padding: 6px 9px 4px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--error-color);
	}
</style>
