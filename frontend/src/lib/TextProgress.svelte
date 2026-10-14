<script lang="ts">
	import { onDestroy, tick, untrack, type Snippet } from 'svelte';
	import { invalidate } from '$app/navigation';
	import { page } from '$app/state';
	import ChunkHover from '$lib/ChunkHover.svelte';
	import HoverToken from '$lib/HoverToken.svelte';
	import ActionKey from '$lib/ActionKey.svelte';
	import SelectionRibbon from '$lib/SelectionRibbon.svelte';
	import ShadowFocus from '$lib/ShadowFocus.svelte';
	import AskTakeover from '$lib/AskTakeover.svelte';
	import LanguageConfirmDialog from '$lib/LanguageConfirmDialog.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import {
		buildSegments,
		buildParagraphs,
		groupParagraphs,
		paragraphTokenPositions,
		splitParagraphsAt
	} from '$lib/segments';
	import { excerptPanel } from '$lib/excerptState.svelte';
	import type { ExcerptEntry } from '$lib/practice/excerpts';
	import { mobile } from '$lib/mobile.svelte';
	import { readerUi } from '$lib/readerUi.svelte';
	import { studyReport } from '$lib/studyReport.svelte';
	import {
		selection,
		selectedText,
		selectedTokens,
		type SelectionRect
	} from '$lib/selection.svelte';
	import { writeTextToClipboard } from '$lib/selectionClipboard';
	import { captureAnalytics } from '$lib/analytics';
	import { buildWordIndex, setWordLead, speakingPosition, wordLead } from '$lib/wordSync';
	import { isPipelineComplete, tokenAnchorId } from '$lib/textReport';
	import {
		canShowNative,
		chunkPhrase,
		chunkWords,
		headTokenPosition,
		nativeSegments,
		sentencesForParagraph
	} from '$lib/nativeTranscript';
	import { transcriptMode } from '$lib/transcriptMode.svelte';
	import { ProcessingStepStatus, type Text } from '$lib/gen/text/v1/text_pb';

	type TokenTiming = { startMillis: number; endMillis: number };

	type Props = {
		textId: string;
		initialText?: Text | null;
		initialSavedSenses?: Record<string, string>;
		threadTitle?: string;
		// Whole-text per-token audio alignment and the video's live playback
		// position, both owned by the page that embeds a video (e.g.
		// thread/[id]) -- absent entirely for pasted-text threads, in which
		// case the paragraph gutter/highlight never render.
		tokenTimings?: Map<number, TokenTiming> | null;
		currentTimeMillis?: number | null;
		// Extrapolated playhead for word-level sync (see wordSync.ts); read
		// from an animation-frame loop, so it is a plain function, not state.
		playheadMillis?: () => number | null;
		isPlaying?: boolean;
		onSeek?: (millis: number) => void;
		// Optional sticky chrome rendered above the passage. Deep links position
		// their token below its live bottom edge instead of behind it.
		scrollObstruction?: HTMLElement;
		// Video excerpts bracketed in the transcript, each headed by
		// excerptHeader (time range + the action for its state).
		excerpts?: ExcerptEntry[];
		excerptHeader?: Snippet<[ExcerptEntry]>;
		// Called with a processing step's key when a poll sees it become
		// complete, for data the embedding page loads outside this component
		// (e.g. token timings, excerpts).
		onStepComplete?: (key: string) => void;
		// Each poll's fresh text, for the page chrome that mirrors it (the
		// language eyebrow settles when the worker detects the language).
		onText?: (text: Text) => void;
	};

	let {
		textId,
		initialText = null,
		initialSavedSenses = {},
		threadTitle = '',
		tokenTimings = null,
		currentTimeMillis = null,
		playheadMillis,
		isPlaying = false,
		onSeek,
		scrollObstruction,
		excerpts = [],
		excerptHeader,
		onStepComplete,
		onText
	}: Props = $props();

	const slotId = $props.id();

	let text = $state<Text | null>(null);
	let savedSenses = $state<Record<string, string>>({});
	let pollInFlight = false;
	let previousContent = $state('');
	let initialized = $state(false);

	const currentText = $derived(text ?? initialText);
	const renderSavedSenses = $derived(initialized ? savedSenses : initialSavedSenses);
	const steps = $derived(currentText?.processingSteps ?? []);
	const pipelineComplete = $derived(isPipelineComplete(steps));
	const analyzed = $derived(currentText !== null && currentText.analyzedAt !== '');
	const content = $derived(currentText?.content ?? '');
	const segments = $derived(currentText ? buildSegments(currentText.content, currentText.tokens) : []);
	// Excerpts can start or end mid-paragraph; split there so each one's
	// paragraphs can be wrapped as a group.
	const paragraphs = $derived(
		splitParagraphsAt(
			buildParagraphs(segments),
			excerpts.flatMap((e) => [e.tokenStart, e.tokenEnd + 1])
		)
	);
	const blocks = $derived(groupParagraphs(paragraphs, excerpts));

	// --- Native-language transcript ---------------------------------------
	// With the switch on native, each paragraph shows its sentences' translations
	// instead of the source tokens. Aligned chunks are hoverable spans that
	// resolve to a source token (so hover, save and the underline act on the
	// video-language lemma); sentences without usable alignment show whole.
	const nativeView = $derived(
		transcriptMode.current === 'native' &&
			currentText != null &&
			canShowNative({
				language: currentText.language,
				targetLanguage: currentText.targetLanguage,
				sentenceCount: currentText.sentenceTranslations.length
			})
	);
	const tokensByPosition = $derived(new Map((currentText?.tokens ?? []).map((t) => [t.position, t])));
	function nativeSentencesFor(pi: number) {
		return sentencesForParagraph(
			paragraphTokenPositions(paragraphs[pi]),
			currentText?.sentenceTranslations ?? []
		);
	}
	let passageEl = $state<HTMLDivElement | undefined>();

	// --- Video sync: per-paragraph seek time and the currently-active one ---
	// A paragraph's seek time is its earliest aligned token's start time;
	// alignment has real gaps (see audio_alignment.go's lookahead matcher), so
	// a paragraph with no aligned tokens of its own falls back to the nearest
	// earlier paragraph's time rather than showing no control at all.
	const paragraphSeekMillis = $derived.by((): (number | null)[] => {
		if (!tokenTimings) return [];
		const result: (number | null)[] = [];
		let fallback: number | null = null;
		for (const paragraph of paragraphs) {
			let earliest: number | null = null;
			for (const pos of paragraphTokenPositions(paragraph)) {
				const t = tokenTimings.get(pos);
				if (t && (earliest === null || t.startMillis < earliest)) earliest = t.startMillis;
			}
			const value: number | null = earliest ?? fallback;
			result.push(value);
			if (value !== null) fallback = value;
		}
		return result;
	});

	const activeParagraphIndex = $derived.by((): number => {
		if (currentTimeMillis === null) return -1;
		let idx = -1;
		for (let i = 0; i < paragraphSeekMillis.length; i++) {
			const value = paragraphSeekMillis[i];
			if (value !== null && value <= currentTimeMillis) idx = i;
		}
		return idx;
	});

	// --- Word-level sync ---
	// Toggles a class on the spoken token's element directly instead of
	// passing the active position into every HoverToken: updates run at frame
	// rate and the passage holds hundreds of tokens.
	// In the native transcript the words are translated, so per-word timings
	// don't map onto what is on screen. Each aligned chunk lights for the span
	// from its first source word's start to its last source word's end, keyed
	// by the position its element carries in data-token-position.
	const syncTimings = $derived.by((): Map<number, TokenTiming> | null => {
		if (!nativeView || !tokenTimings || !currentText) return tokenTimings;
		const out = new Map<number, TokenTiming>();
		for (const sentence of currentText.sentenceTranslations) {
			for (const seg of nativeSegments(sentence)) {
				if (seg.type !== 'chunk') continue;
				const words = chunkWords(currentText.tokens, seg.tokenStart, seg.tokenEnd);
				const key =
					words.length > 1
						? words[0].position
						: headTokenPosition(currentText.tokens, seg.tokenStart, seg.tokenEnd);
				if (key === null || key === undefined) continue;
				let startMillis = Infinity;
				let endMillis = -Infinity;
				for (let pos = seg.tokenStart; pos <= seg.tokenEnd; pos++) {
					const t = tokenTimings.get(pos);
					if (!t) continue;
					startMillis = Math.min(startMillis, t.startMillis);
					endMillis = Math.max(endMillis, t.endMillis);
				}
				if (startMillis <= endMillis) out.set(key, { startMillis, endMillis });
			}
		}
		return out;
	});
	const wordIndex = $derived(buildWordIndex(syncTimings));
	let speakingEl: Element | null = null;

	function updateSpeakingWord() {
		const millis = playheadMillis?.() ?? null;
		const position = millis === null ? null : speakingPosition(wordIndex, millis + wordLead());
		const next =
			position === null
				? null
				: (passageEl?.querySelector(`[data-token-position="${position}"]`) ?? null);
		if (next === speakingEl) return;
		speakingEl?.classList.remove('speaking');
		next?.classList.add('speaking');
		speakingEl = next;
	}

	// Paused/seeked: refresh once per player update. Playing: every frame.
	$effect(() => {
		void currentTimeMillis;
		void wordIndex;
		void paragraphs; // tokens re-render -> the lit element may be stale
		untrack(() => {
			// Clear by query, not via speakingEl: a seek or re-render can leave
			// the remembered element stale, and nulling it would orphan the class.
			passageEl?.querySelectorAll('.speaking').forEach((el) => el.classList.remove('speaking'));
			speakingEl = null;
			updateSpeakingWord();
		});
	});
	$effect(() => {
		if (!isPlaying || !playheadMillis) return;
		// Live tuning: setWordLead(150) in the console (persisted per browser).
		(window as unknown as { setWordLead?: typeof setWordLead }).setWordLead = setWordLead;
		let frame = requestAnimationFrame(function tick() {
			updateSpeakingWord();
			frame = requestAnimationFrame(tick);
		});
		return () => cancelAnimationFrame(frame);
	});
	onDestroy(() => speakingEl?.classList.remove('speaking'));

	// Auto-scroll follows the active paragraph, but a manual scroll (the
	// learner deliberately looking elsewhere) suppresses it for a while so it
	// doesn't fight them; clicking a gutter icon is itself an intentional
	// "resync" action, so it lifts the suppression immediately.
	const AUTO_SCROLL_SUPPRESS_MS = 4000;
	let userScrolledAt = 0;

	function onManualScroll(event: Event) {
		// Scrolling / dragging inside the bottom sheet is not the reader looking
		// away from the passage -- don't suppress transcript auto-follow for it.
		if (event.target instanceof Element && event.target.closest('[data-bottom-sheet]')) return;
		userScrolledAt = Date.now();
	}

	// Tapping a token to inspect it is an intentional "look here" -- let the
	// passage recentre the word above the sheet.
	$effect(() => {
		if (readerUi.inspectedToken) userScrolledAt = 0;
	});

	$effect(() => {
		if (!onSeek) return;
		window.addEventListener('wheel', onManualScroll, { passive: true });
		window.addEventListener('touchmove', onManualScroll, { passive: true });
		return () => {
			window.removeEventListener('wheel', onManualScroll);
			window.removeEventListener('touchmove', onManualScroll);
		};
	});

	$effect(() => {
		const idx = activeParagraphIndex;
		if (idx < 0 || !passageEl) return;
		if (Date.now() - userScrolledAt < AUTO_SCROLL_SUPPRESS_MS) return;
		const el = passageEl.querySelector(`[data-paragraph-index="${idx}"]`);
		if (!(el instanceof HTMLElement)) return;
		if (mobile.active) {
			// "Centre" means centred in the region the sheet leaves uncovered,
			// not the viewport -- otherwise the active paragraph hides behind a
			// half sheet. 44 = the fixed top bar. untrack the sheet height so a
			// live sheet drag doesn't re-fire this scroll every frame.
			const rect = el.getBoundingClientRect();
			const sheetH = untrack(() => readerUi.sheetHeightPx);
			const visibleH = Math.max(120, window.innerHeight - sheetH - 44);
			const targetTop = window.scrollY + rect.top - 44 - Math.max(0, (visibleH - rect.height) / 2);
			window.scrollTo({ top: targetTop, behavior: 'smooth' });
		} else {
			el.scrollIntoView({ block: 'center', behavior: 'smooth' });
		}
	});

	function seekToParagraph(pi: number) {
		const millis = paragraphSeekMillis[pi];
		if (millis === null || millis === undefined) return;
		userScrolledAt = 0;
		onSeek?.(millis);
	}

	function scrollDeepLinkedTokenIntoView(target: HTMLElement) {
		const targetRect = target.getBoundingClientRect();
		const gap = 24;
		const sheetHeight = mobile.active ? untrack(() => readerUi.sheetHeightPx) : 0;
		const visibleBottom = Math.max(gap, window.innerHeight - sheetHeight - gap);

		if (scrollObstruction) {
			const obstructionBottom = Math.min(
				window.innerHeight,
				Math.max(0, scrollObstruction.getBoundingClientRect().bottom)
			);
			const desiredTop = Math.min(obstructionBottom + gap, visibleBottom - targetRect.height);
			window.scrollTo({
				top: window.scrollY + targetRect.top - Math.max(gap, desiredTop),
				behavior: 'auto'
			});
			return;
		}

		// Preserve the old centred landing position when the reader has no
		// floating media, while keeping mobile's bottom sheet out of the usable
		// viewport.
		const visibleTop = mobile.active ? 44 : 0;
		const visibleHeight = Math.max(120, visibleBottom - visibleTop);
		const desiredTop = visibleTop + Math.max(0, (visibleHeight - targetRect.height) / 2);
		window.scrollTo({
			top: window.scrollY + targetRect.top - desiredTop,
			behavior: 'auto'
		});
	}

	// /vocab/[id]'s contexts use the legacy `#token-<position>` hash. Report
	// chips use `#token-<textId>-<position>` so identical positions across
	// passages remain unambiguous. The browser cannot honour either hash on its
	// own when a text is still analyzing, so resolve them after the passage
	// renders and focus the token to open its existing HoverToken card.
	let scrolledToHash = $state('');
	$effect(() => {
		const hash = page.url.hash;
		if (segments.length === 0 || hash === '' || hash === scrolledToHash) return;

		const sourceAwarePrefix = `#token-${textId}-`;
		const sourceAwarePosition = hash.startsWith(sourceAwarePrefix)
			? hash.slice(sourceAwarePrefix.length)
			: null;
		const legacyPosition = /^#token-(\d+)$/.exec(hash)?.[1] ?? null;
		const rawPosition = sourceAwarePosition ?? legacyPosition;
		if (rawPosition === null || !/^\d+$/.test(rawPosition)) return;

		const tokenPosition = Number(rawPosition);
		scrolledToHash = hash;
		tick().then(() => {
			const target = passageEl?.querySelector(`[data-token-position="${tokenPosition}"]`);
			if (!(target instanceof HTMLElement)) return;
			scrollDeepLinkedTokenIntoView(target);
			target.focus({ preventScroll: true });
			// A brief mark so the eye lands on the right word in a wall of
			// text. Removed on animation end rather than a timer, so the
			// global prefers-reduced-motion block (which collapses the
			// duration) still cleans up.
			target.classList.add('deep-linked');
			target.addEventListener('animationend', () => target.classList.remove('deep-linked'), {
				once: true
			});
		});
	});

	$effect(() => {
		if (initialized) return;
		text = initialText;
		savedSenses = { ...initialSavedSenses };
		previousContent = initialText?.content ?? '';
		initialized = true;
	});

	// Hand this text to the study panel, which aggregates across every
	// TextProgress currently mounted. savedSenses is published as the LIVE
	// object, never a copy -- HoverToken mutates it by reference and the
	// panel's coverage derives from reading its keys. (Before the init
	// effect below runs, it is briefly the raw initialSavedSenses prop rather
	// than a proxy; that resolves within the same first flush.)
	$effect(() => {
		studyReport.publish(slotId, {
			textId,
			tokens: currentText?.tokens ?? [],
			savedSenses: renderSavedSenses,
			sentenceTranslations: currentText?.sentenceTranslations ?? [],
			steps,
			analyzed
		});
	});

	// onDestroy rather than an effect cleanup: cleanup fires on every re-run,
	// so polling would churn a release/publish pair every two seconds.
	onDestroy(() => studyReport.release(slotId));

	// Tell the mobile chrome whether the gesture key has anything to show yet
	// (and whether to include the ▶-seek row). The `?` trigger lives in the
	// top bar and the popover in the layout, so both need this hoisted.
	$effect(() => {
		readerUi.setKeyContext(
			analyzed && currentText !== null && currentText.tokens.length > 0,
			!!onSeek
		);
	});
	onDestroy(() => readerUi.setKeyContext(false, false));

	async function poll() {
		if (pollInFlight) return;
		pollInFlight = true;
		try {
			const response = await fetch(`/submit/text/${textId}`, {
				headers: { accept: 'application/json' },
				cache: 'no-store'
			});
			if (!response.ok) return;

			const next = (await response.json()) as {
				text: Text;
				savedSenses: Record<string, string>;
			};
			const contentChanged = next.text.content !== previousContent;
			const wasComplete = pipelineComplete;
			const previouslyComplete = new Set(
				steps.filter((step) => step.status === ProcessingStepStatus.COMPLETE).map((step) => step.key)
			);
			text = next.text;
			savedSenses = next.savedSenses;
			previousContent = next.text.content;
			onText?.(next.text);

			if (contentChanged || (!wasComplete && pipelineComplete)) {
				void invalidate('app:threads');
			}
			for (const step of next.text.processingSteps) {
				if (step.status === ProcessingStepStatus.COMPLETE && !previouslyComplete.has(step.key)) {
					onStepComplete?.(step.key);
				}
			}
		} catch {
			// A transient BFF/network failure should not stop the next poll.
		} finally {
			pollInFlight = false;
		}
	}

	// The worker paused on a low-confidence audio language detection. Saving
	// the answer re-homes the text to that language, so refresh the
	// text and thread data (the rail and study language follow it) and let
	// polling carry on through the resumed pipeline.
	const languageConfirmation = $derived(currentText?.languageConfirmation);
	async function confirmLanguage(language: string) {
		const response = await fetch(`/api/text/${textId}/language`, {
			method: 'PUT',
			headers: { 'content-type': 'application/json' },
			body: JSON.stringify({ language })
		});
		if (!response.ok) throw new Error(`confirm language: HTTP ${response.status}`);
		await poll();
		void invalidate('app:threads');
	}

	$effect(() => {
		const shouldPoll = currentText === null || !pipelineComplete;
		if (!shouldPoll) return;

		void poll();
		const timer = window.setInterval(() => void poll(), 2000);
		return () => window.clearInterval(timer);
	});

	// --- Multi-word selection ---------------------------------------------
	// This is the only component that sees the whole passage and its token
	// list, so it owns the selection listeners and hosts the ribbon (handoff).
	// The listeners live on the three-column shell, not just the passage <p>,
	// so a drag can begin anywhere in the centre band the way native text
	// selection does; the token under the pointer is resolved per-event.

	function tokenPositionAt(target: EventTarget | null): number | null {
		const el = target instanceof Element ? target.closest('.token') : null;
		if (!(el instanceof HTMLElement) || el.dataset.tokenPosition === undefined) return null;
		const pos = Number(el.dataset.tokenPosition);
		return Number.isFinite(pos) ? pos : null;
	}

	function measure(lo: number, hi: number): SelectionRect | null {
		const main = passageEl?.closest('main');
		const first = passageEl?.querySelector(`[data-token-position="${lo}"]`);
		const last = passageEl?.querySelector(`[data-token-position="${hi}"]`);
		if (!main || !(first instanceof HTMLElement) || !(last instanceof HTMLElement)) return null;
		const mr = main.getBoundingClientRect();
		const f = first.getBoundingClientRect();
		const l = last.getBoundingClientRect();
		return {
			centreX: (f.left + l.right) / 2 - mr.left,
			lastLineBottom: l.bottom - mr.top,
			firstLineTop: f.top - mr.top,
			height: l.bottom - f.top,
			columnWidth: mr.width
		};
	}

	let lastOverPosition = -1;

	function onPassageMouseDown(event: MouseEvent) {
		if (event.button !== 0) return;
		const el = event.target instanceof Element ? event.target : null;
		// Mousedowns on the ribbon / a takeover, or on either rail / the sheet,
		// are not the start of a new selection.
		if (
			el?.closest('[data-selection-ui]') ||
			el?.closest('.sidebar, [data-study-panel], [data-bottom-sheet]')
		)
			return;
		// A stray native highlight (from a drag that began outside the shell,
		// where user-select: none never applied) does not collapse on its own
		// when the click lands in the reader -- clear it so a dismiss click
		// actually dismisses.
		window.getSelection()?.removeAllRanges();
		// A new drag wipes any open card / takeover before it starts. It arms
		// even when it begins in the margins around the text -- the first word
		// the pointer crosses becomes the anchor.
		selection.clear();
		selection.begin(textId, tokenPositionAt(event.target));
	}

	function onPassageMouseOver(event: MouseEvent) {
		if (!selection.dragging) return;
		const pos = tokenPositionAt(event.target);
		if (pos === null || pos === lastOverPosition) return;
		lastOverPosition = pos;
		selection.extend(pos);
	}

	function onPassageMouseUp() {
		if (!selection.dragging) return;
		lastOverPosition = -1;
		selection.resolve(currentText?.tokens ?? [], measure);
	}

	function onPassageMouseLeave() {
		selection.cancelDrag();
	}

	// Bind to the three-column shell, not just the passage <p>, so a drag can
	// begin anywhere in the centre band -- the text, its margins, and the
	// gutters out to the rails. onPassageMouseDown filters out the rails and
	// the selection UI itself. Falls back to <main> if the shell class moves.
	$effect(() => {
		const surface = passageEl?.closest<HTMLElement>('.three-column-layout') ?? passageEl?.closest('main');
		if (!surface) return;
		surface.addEventListener('mousedown', onPassageMouseDown, true);
		surface.addEventListener('mouseover', onPassageMouseOver);
		surface.addEventListener('mouseup', onPassageMouseUp);
		surface.addEventListener('mouseleave', onPassageMouseLeave);
		return () => {
			surface.removeEventListener('mousedown', onPassageMouseDown, true);
			surface.removeEventListener('mouseover', onPassageMouseOver);
			surface.removeEventListener('mouseup', onPassageMouseUp);
			surface.removeEventListener('mouseleave', onPassageMouseLeave);
		};
	});

	// --- Touch: long-press then drag = phrase selection ------------------
	// The mouse listeners above never see a real touch drag (compat mouse
	// events only fire for taps). A 500ms stationary long-press arms the same
	// selection.begin/extend/resolve flow; a quick tap falls through to
	// HoverToken's onclick (single-word inspect). Desktop is untouched.
	let lpTimer: ReturnType<typeof setTimeout> | undefined;
	let lpStartX = 0;
	let lpStartY = 0;
	let lpCandidate = false;
	let lpArmed = false;
	let lpPos: number | null = null;

	function clearLongPress() {
		if (lpTimer !== undefined) clearTimeout(lpTimer);
		lpTimer = undefined;
		lpCandidate = false;
	}

	function touchSurface(): HTMLElement | null {
		return (
			passageEl?.closest<HTMLElement>('.three-column-layout') ??
			passageEl?.closest<HTMLElement>('main') ??
			null
		);
	}

	function onPassagePointerDown(event: PointerEvent) {
		if (event.pointerType !== 'touch') return;
		const el = event.target instanceof Element ? event.target : null;
		if (
			el?.closest('[data-selection-ui]') ||
			el?.closest('.sidebar, [data-study-panel], [data-bottom-sheet]')
		)
			return;
		lpCandidate = true;
		lpArmed = false;
		lpStartX = event.clientX;
		lpStartY = event.clientY;
		lpPos = tokenPositionAt(event.target);
		if (lpTimer !== undefined) clearTimeout(lpTimer);
		lpTimer = setTimeout(() => {
			if (!lpCandidate) return;
			lpArmed = true;
			lpCandidate = false;
			window.getSelection()?.removeAllRanges();
			selection.clear();
			selection.begin(textId, lpPos);
			navigator.vibrate?.(10);
			const surface = touchSurface();
			if (surface) surface.style.touchAction = 'none';
		}, 500);
	}

	function onPassagePointerMove(event: PointerEvent) {
		if (event.pointerType !== 'touch') return;
		if (lpCandidate) {
			if (Math.hypot(event.clientX - lpStartX, event.clientY - lpStartY) > 10) clearLongPress();
			return;
		}
		if (!lpArmed || !selection.dragging) return;
		event.preventDefault();
		const pos = tokenPositionAt(document.elementFromPoint(event.clientX, event.clientY));
		if (pos !== null && pos !== lastOverPosition) {
			lastOverPosition = pos;
			selection.extend(pos);
		}
	}

	function onPassagePointerUp(event: PointerEvent) {
		if (event.pointerType !== 'touch') return;
		clearLongPress();
		if (!lpArmed) return;
		lpArmed = false;
		lastOverPosition = -1;
		selection.resolve(currentText?.tokens ?? [], measure);
		const surface = touchSurface();
		if (surface) surface.style.touchAction = '';
	}

	function onPassagePointerCancel(event: PointerEvent) {
		if (event.pointerType !== 'touch') return;
		clearLongPress();
		if (!lpArmed) return;
		lpArmed = false;
		selection.cancelDrag();
		const surface = touchSurface();
		if (surface) surface.style.touchAction = '';
	}

	$effect(() => {
		if (!mobile.active) return;
		const surface = touchSurface();
		if (!surface) return;
		surface.addEventListener('pointerdown', onPassagePointerDown);
		surface.addEventListener('pointermove', onPassagePointerMove, { passive: false });
		surface.addEventListener('pointerup', onPassagePointerUp);
		surface.addEventListener('pointercancel', onPassagePointerCancel);
		return () => {
			surface.removeEventListener('pointerdown', onPassagePointerDown);
			surface.removeEventListener('pointermove', onPassagePointerMove);
			surface.removeEventListener('pointerup', onPassagePointerUp);
			surface.removeEventListener('pointercancel', onPassagePointerCancel);
		};
	});

	// Suppress the browser's own text highlight across the shell while a token
	// drag is live, so it does not fight the token-boundary highlight.
	$effect(() => {
		const surface = passageEl?.closest<HTMLElement>('.three-column-layout') ?? passageEl?.closest('main');
		if (!(surface instanceof HTMLElement)) return;
		surface.style.userSelect = selection.dragging ? 'none' : '';
		return () => {
			surface.style.userSelect = '';
		};
	});

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && selection.textId === textId) selection.clear();
	}

	function onWindowCopy(event: ClipboardEvent) {
		if (!currentText || selection.textId !== textId || !selection.range) return;

		// A custom phrase can remain selected while the learner works in another
		// control. Never replace a real DOM selection or a form control's copy.
		const target = event.target;
		if (
			(target instanceof HTMLElement &&
				(target.isContentEditable || target.closest('input, textarea, [contenteditable]'))) ||
			window.getSelection()?.isCollapsed === false
		)
			return;

		const text = selectedText(currentText.content, currentText.tokens, selection.range);
		if (writeTextToClipboard(event, text)) {
			captureAnalytics('selection copied', {
				text_id: textId,
				language: currentText.language,
				source: 'custom_selection',
				token_count: selectedTokens(currentText.tokens, selection.range).length
			});
		}
	}

	const takeoverOpen = $derived(
		selection.textId === textId && (selection.focusOpen || selection.askOpen)
	);

	const selectionAnnouncement = $derived(
		selection.range && selection.textId === textId && currentText
			? selectedText(currentText.content, currentText.tokens, selection.range)
			: ''
	);
</script>

<svelte:window onkeydown={onWindowKeydown} oncopy={onWindowCopy} />

{#if languageConfirmation}
	<LanguageConfirmDialog
		open
		detected={languageConfirmation.detectedLanguage}
		candidates={languageConfirmation.candidateLanguages}
		onConfirm={confirmLanguage}
	/>
{/if}

{#if analyzed && currentText && currentText.tokens.length > 0 && !mobile.active && !takeoverOpen}
	<!-- Mobile mounts the gesture key inside the study sheet's full detent.
	     The Shadow / Ask takeovers cover <main>'s box only, so the gutter card
	     would peek out beside them; unmount it (its open state is persisted). -->
	<ActionKey hasVideo={!!onSeek} />
{/if}

<div
	bind:this={passageEl}
	class="passage"
	class:selecting={selection.dragging}
	data-text-id={textId}
>
	{#if analyzed && currentText && currentText.tokens.length > 0}
		{#snippet paragraphBlock(pi: number)}
			{@const paragraph = paragraphs[pi]}
			<p class="paragraph" class:active-paragraph={pi === activeParagraphIndex} data-paragraph-index={pi}>
				{#if onSeek && paragraphSeekMillis[pi] !== null && paragraphSeekMillis[pi] !== undefined}
					<button
						type="button"
						class="seek-gutter"
						data-selection-ui
						aria-label={m.seekParagraphLabel()}
						onclick={() => seekToParagraph(pi)}
					>▶</button>
				{/if}
				{#if nativeView}
					{#each nativeSentencesFor(pi) as sentence, si (sentence.position)}
						{#if si > 0}{' '}{/if}
						{#each nativeSegments(sentence) as seg, gi (gi)}
							{#if seg.type === 'chunk'}
								{@const words = chunkWords(currentText.tokens, seg.tokenStart, seg.tokenEnd)}
								{@const head = headTokenPosition(currentText.tokens, seg.tokenStart, seg.tokenEnd)}
								{@const headToken = head === null ? undefined : tokensByPosition.get(head)}
								{#if words.length > 1}
									<ChunkHover
										tokens={words}
										label={seg.text}
										phrase={chunkPhrase(currentText.content, words)}
										textId={currentText.id}
										savedSenses={renderSavedSenses}
										anchorId={tokenAnchorId(textId, words[0].position)}
									/>
								{:else if headToken}
									<HoverToken
										token={headToken}
										label={seg.text}
										sourceView
										textId={currentText.id}
										savedSenses={renderSavedSenses}
										anchorId={tokenAnchorId(textId, headToken.position)}
									/>
								{:else}
									{seg.text}
								{/if}
							{:else if seg.type === 'sentence'}
								<span title={seg.sourceText}>{seg.text}</span>
							{:else}
								{seg.text}
							{/if}
						{/each}
					{/each}
				{:else}
					{#each paragraph as segment, i (i)}
						{#if segment.type === 'token'}
							<HoverToken
								token={segment.token}
								textId={currentText.id}
								savedSenses={renderSavedSenses}
								anchorId={tokenAnchorId(textId, segment.token.position)}
							/>
						{:else}
							{segment.text}
						{/if}
					{/each}
				{/if}
			</p>
		{/snippet}
		{#each blocks as block (block.indices[0])}
			{#if block.range}
				<div
					class="excerpt-group {block.range.state}"
					class:hovered={excerptPanel.hovered === block.range.tokenStart}
					data-excerpt-start={block.range.tokenStart}
				>
					{#if !takeoverOpen}
						<span class="excerpt-bracket" aria-hidden="true"></span>
					{/if}
					{#if excerptHeader}
						<div class="excerpt-head" data-selection-ui>{@render excerptHeader(block.range)}</div>
					{/if}
					{#each block.indices as pi (pi)}
						{@render paragraphBlock(pi)}
					{/each}
				</div>
			{:else}
				{@render paragraphBlock(block.indices[0])}
			{/if}
		{/each}
	{:else if content}
		<p class="paragraph">{content}</p>
	{/if}
</div>

{#if currentText && selection.textId === textId}
	{#if selection.range && !selection.askOpen && !selection.focusOpen && !mobile.active}
		<!-- Mobile renders the five phrase actions in the sheet inspector slot
		     (GlossInspector), not as a floating toolbar. -->
		<SelectionRibbon
			{textId}
			tokens={currentText.tokens}
			sentenceTranslations={currentText.sentenceTranslations}
			savedSenses={renderSavedSenses}
		/>
	{/if}
	{#if selection.focusOpen}
		<ShadowFocus {textId} content={currentText.content} tokens={currentText.tokens} />
	{/if}
	{#if selection.askOpen}
		<AskTakeover
			{textId}
			content={currentText.content}
			tokens={currentText.tokens}
			{threadTitle}
		/>
	{/if}
{/if}

<p class="sr-only" aria-live="polite">{selectionAnnouncement}</p>

<style>
	.passage {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body);
		line-height: 1.85;
		color: var(--text-color);
	}

	.paragraph {
		position: relative;
		margin: 0 0 1.1em;
		white-space: pre-wrap;
	}

	.paragraph:last-child {
		margin-bottom: 0;
	}

	/* A video excerpt: its paragraphs, a header row, and a bracket in the
	   right margin. "next" is tinted; "done" goes green. */
	.excerpt-group {
		--excerpt-ink: color-mix(in srgb, var(--sub-color) 55%, transparent);
		position: relative;
		margin: 0 -14px 1.1em;
		padding: 10px 14px 2px;
		border-radius: var(--radius-sm);
		transition: background 160ms ease, box-shadow 160ms ease;
	}

	.excerpt-group:last-child {
		margin-bottom: 0;
	}

	.excerpt-group .paragraph {
		margin-bottom: 0.9em;
	}

	.excerpt-group.next {
		--excerpt-ink: var(--main-color);
		background: color-mix(in srgb, var(--main-color) 4%, transparent);
	}

	.excerpt-group.done {
		--excerpt-ink: var(--success-color);
	}

	.excerpt-group.hovered {
		background: color-mix(in srgb, var(--main-color) 5%, transparent);
		box-shadow: inset 2px 0 0 var(--main-color);
	}

	.excerpt-bracket {
		position: absolute;
		top: 6px;
		right: -22px;
		bottom: 6px;
		width: 8px;
		border: 1.5px solid var(--excerpt-ink);
		border-left: none;
	}

	.excerpt-head {
		margin-bottom: 6px;
		color: var(--excerpt-ink);
		white-space: normal;
	}

	/* The phone gutter is too narrow for the margin bracket; tuck it inside. */
	@media (max-width: 700px) {
		.excerpt-group {
			margin: 0 -10px 1.1em;
			padding: 10px 16px 2px 10px;
		}

		.excerpt-bracket {
			right: 2px;
			width: 6px;
		}
	}

	/* Highlights the paragraph the video is currently on top of. Background
	   only, same discipline as the token-level status/pool/selection tints in
	   HoverToken, so it composes rather than fighting them. */
	/* The word being spoken. Background only, like the paragraph tint, so it
	   composes with the mastery underline and selection/staged tints. No
	   transition: at frame rate a fade would smear across fast words. */
	.passage :global(.token.speaking),
	.passage :global(.chunk.speaking) {
		background: color-mix(in srgb, var(--main-color) 28%, transparent);
	}

	.paragraph.active-paragraph {
		background: color-mix(in srgb, var(--main-color) 6%, transparent);
		border-radius: var(--radius-sm);
	}

	/* Sits in the margin the reading column already has to spare. Kept faint
	   (0.55) at rest so it never competes with the token-level hover card or
	   the drag-selection affordance; brightens on paragraph hover/focus and
	   on the active (video-synced) paragraph. */
	.seek-gutter {
		position: absolute;
		left: -1.75rem;
		top: 0.1em;
		width: 1.4rem;
		height: 1.4rem;
		display: grid;
		place-items: center;
		font-size: var(--text-label-sm);
		line-height: 1;
		color: var(--sub-color);
		background: transparent;
		border: 1px solid transparent;
		border-radius: 50%;
		cursor: pointer;
		opacity: 0.55;
		transition: opacity 120ms ease, color 120ms ease, border-color 120ms ease;
	}

	.paragraph:hover .seek-gutter,
	.seek-gutter:focus-visible {
		opacity: 1;
	}

	.paragraph.active-paragraph .seek-gutter {
		opacity: 1;
		color: var(--main-color);
		border-color: var(--main-color);
	}

	.seek-gutter:hover,
	.seek-gutter:focus-visible {
		color: var(--main-color);
		border-color: var(--main-color);
		outline: none;
	}

	/* While dragging a selection, keep the browser's own highlight from
	   fighting the token-boundary highlight. */
	.passage.selecting {
		user-select: none;
	}

	.sr-only {
		position: absolute;
		width: 1px;
		height: 1px;
		margin: -1px;
		padding: 0;
		border: 0;
		clip-path: inset(50%);
		overflow: hidden;
		white-space: nowrap;
	}

	/* Mobile: the seek gutter moves inside the column since the negative left
	   margin would clip against the tighter page gutter. Rather than reserving
	   a full-height left column, only the first line is indented (text-indent)
	   so the button has room beside it; wrapped lines and the active-paragraph
	   tint use the full column width. */
	@media (max-width: 700px) {
		.passage {
			font-size: var(--text-title-sm);
			line-height: 1.8;
		}

		.paragraph {
			text-indent: 2.6rem;
		}

		.seek-gutter {
			left: 0;
			top: 0.15em;
			width: 1.9rem;
			height: 1.9rem;
			font-size: var(--text-label-md);
			text-indent: 0;
		}
	}

</style>
