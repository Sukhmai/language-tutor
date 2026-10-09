<script lang="ts">
	// The mobile course picker: the lockup dropdown's list, in a modal sheet
	// summoned from the mobile bar's "/ Spanish ▾". Modal behaviour (scroll
	// lock, focus trap, Escape) mirrors SettingsSheet; the chrome is
	// SheetShell so it can't drift from the other sheets. Rows reuse the
	// desktop row anatomy at touch size.

	import CourseMark from '$lib/CourseMark.svelte';
	import SheetShell from '$lib/SheetShell.svelte';
	import { courseKey, sameCourse, type Course, type CourseState } from '$lib/course';
	import { switchCourse } from '$lib/courseSwitch';
	import { languageDisplayName } from '$lib/languages';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { tick } from 'svelte';

	let {
		open,
		course,
		onClose
	}: {
		open: boolean;
		course: CourseState;
		onClose: () => void;
	} = $props();

	const locale = getLocale();
	let sheetEl: HTMLElement | undefined = $state();
	let pending = $state(false);
	let failed = $state(false);

	$effect(() => {
		if (!open) return;

		failed = false;
		const previousOverflow = document.body.style.overflow;
		document.body.style.overflow = 'hidden';
		void tick().then(() =>
			sheetEl?.querySelector<HTMLButtonElement>('[role="option"][aria-selected="true"]')?.focus()
		);

		return () => {
			document.body.style.overflow = previousOverflow;
		};
	});

	async function select(next: Course) {
		if (pending) return;
		if (sameCourse(next, course.active)) {
			onClose();
			return;
		}
		pending = true;
		const ok = await switchCourse(course.active, next, 'mobile_bar');
		pending = false;
		if (ok) onClose();
		else failed = true;
	}

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && open) onClose();
	}

	function trapFocus(event: KeyboardEvent) {
		if (event.key !== 'Tab' || !sheetEl) return;
		const focusable = Array.from(sheetEl.querySelectorAll<HTMLElement>('button:not([disabled])'));
		if (focusable.length === 0) return;
		const first = focusable[0];
		const last = focusable[focusable.length - 1];
		if (event.shiftKey && document.activeElement === first) {
			event.preventDefault();
			last.focus();
		} else if (!event.shiftKey && document.activeElement === last) {
			event.preventDefault();
			first.focus();
		}
	}
</script>

<svelte:window onkeydown={onWindowKeydown} />

<SheetShell
	bind:sheetEl
	id="mobile-course-sheet"
	label={m.courseListLabel()}
	role="dialog"
	modal
	motion="modal"
	{open}
	scrimVisible={open}
	onScrimClick={onClose}
	ariaHidden={!open}
	inert={!open}
	zIndex={22}
	onSheetKeydown={trapFocus}
>
	{#snippet header()}
		<div class="title-row">
			<p>{m.courseListLabel()}</p>
			<button type="button" class="close" aria-label={m.courseSheetCloseLabel()} onclick={onClose}
				>×</button
			>
		</div>
	{/snippet}

	<ul class="list" role="listbox" aria-label={m.courseListLabel()} aria-busy={pending}>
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
					<CourseMark code={c.language} size={28} />
					<span class="text">
						<span class="name">{languageDisplayName(c.language, locale)}</span>
						<span class="direction">
							{m.courseFromLanguage({ language: languageDisplayName(c.targetLanguage, locale) })}
						</span>
					</span>
					{#if active}<span class="dot" aria-hidden="true"></span>{/if}
				</button>
			</li>
		{/each}
	</ul>
	{#if failed}
		<p class="error" role="alert">{m.courseSwitchFailed()}</p>
	{/if}
</SheetShell>

<style>
	.title-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding: 6px 16px 12px;
	}

	.title-row p {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.close {
		position: relative;
		display: grid;
		place-items: center;
		width: 32px;
		height: 32px;
		margin: -6px -8px -6px 0;
		padding: 0;
		border: none;
		background: none;
		color: var(--sub-color);
		font-size: var(--text-body);
		line-height: 1;
		cursor: pointer;
	}

	.close::after {
		position: absolute;
		inset: -6px;
		content: '';
	}

	.list {
		margin: 0;
		padding: 0 12px calc(1.25rem + env(safe-area-inset-bottom, 0));
		list-style: none;
	}

	.list li + li {
		margin-top: 2px;
	}

	.option {
		display: flex;
		align-items: center;
		gap: 12px;
		width: 100%;
		min-height: 52px;
		padding: 8px 10px;
		border: none;
		border-radius: var(--radius-sm);
		background: none;
		color: var(--text-color);
		text-align: left;
		cursor: pointer;
	}

	.option.active {
		background: color-mix(in srgb, var(--main-color) 20%, transparent);
	}

	.option:disabled {
		cursor: progress;
	}

	.close:focus-visible,
	.option:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.text {
		flex: 1;
		display: flex;
		flex-direction: column;
		gap: 3px;
		min-width: 0;
	}

	.name {
		font-family: var(--font-body);
		font-size: var(--text-body);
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
		margin: 0 22px 1rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--error-color);
	}
</style>
