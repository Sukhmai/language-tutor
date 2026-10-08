<script lang="ts">
	import { untrack } from 'svelte';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import StrengthChip from '$lib/StrengthChip.svelte';
	import VocabWord from '$lib/VocabWord.svelte';
	import AudioContextPlayer from '$lib/AudioContextPlayer.svelte';
	import TargetText from '$lib/TargetText.svelte';
	import { learnerSlice } from '$lib/practice/learnerTokens';
	import { provideTextContext } from '$lib/provideTextContext.svelte';
	import { passageColorVar } from '$lib/passageColor';
	import { statusColorVar } from '$lib/wordLabels';
	import { formatClock, formatClockRange } from '$lib/formatClock';
	import { VIDEO_SET_SHAPE, videoKindLabel } from '$lib/practice/videoSets';
	import { parseJSON, passageSegments, tierDirection } from '$lib/practice/videoRecap';
	import type { RecapItem } from '$lib/gen/practice/v1/practice_pb';
	import type { TextSlice } from '$lib/textContext';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// The excerpt's text, loaded once by the server; the passage and the lines
	// quoted in the rows each pick their token range from it.
	provideTextContext(
		() => data.textContext,
		() => data.recap.summary?.textId ?? ''
	);

	type Prompt = {
		instruction?: string;
		word?: string;
		text?: string;
		options?: string[];
		before?: string;
		after?: string;
		audio_start?: number;
		audio_end?: number;
	};
	type Answer = { translation?: string; text?: string; correct?: string };
	type Response = { answer?: string; correction?: string; tokens?: unknown };

	const recap = $derived(data.recap);
	const summary = $derived(recap.summary!);
	const items = $derived(recap.items);
	const threadHref = $derived(`/thread/${recap.threadId}`);
	const hasAudio = $derived(summary.hasAudio);

	function atHref(millis: number): string {
		return `${threadHref}?t=${Math.floor(millis / 1000)}`;
	}

	const WORD_KINDS = new Set(['meaning', 'recognition', 'cloze', 'use']);
	const isWordItem = (item: RecapItem) => WORD_KINDS.has(item.kind) && item.lemma !== '';
	const graded = (item: RecapItem) => item.attemptStatus === 'graded';
	const missed = (item: RecapItem) => graded(item) && !item.correct;

	// The row's headline: the lemma for word items, otherwise the line or
	// question the item was about.
	function rowText(item: RecapItem): string {
		if (isWordItem(item)) return item.lemma;
		const prompt = parseJSON<Prompt>(item.promptJson) ?? {};
		if (item.kind === 'shadow') return prompt.text ?? '';
		if (item.kind === 'dictation') return parseJSON<Answer>(item.answerJson)?.text ?? '';
		return prompt.instruction ?? '';
	}

	function rowMark(item: RecapItem): '' | 'up' | 'wrong' {
		if (missed(item)) return 'wrong';
		if (item.correct && tierDirection(item.strengthFrom, item.strengthTo) === 'up') return 'up';
		return '';
	}

	// `range` is the token range the text was cut from, so it renders hoverable;
	// `blank` is a token in that range shown as ___ (a cloze's answer).
	type Detail = {
		label: string;
		text: string;
		italic?: boolean;
		wrong?: boolean;
		fix?: string;
		at?: number;
		range?: [number, number];
		blank?: number;
		/** The learner's own sentence, with the tokens the grader kept; hovers read-only. */
		learner?: TextSlice;
	};

	function details(item: RecapItem): Detail[] {
		const prompt = parseJSON<Prompt>(item.promptJson) ?? {};
		const answer = parseJSON<Answer>(item.answerJson) ?? {};
		const response = parseJSON<Response>(item.responseJson);
		const said = response?.answer ?? '';
		const wrong = missed(item);
		const seenIn: Detail[] =
			hasAudio && item.startMillis >= 0
				? [{ label: m.practiceRecapDetailSeenIn(), text: '', at: item.startMillis }]
				: [];
		const out: Detail[] = [];
		switch (item.kind) {
			case 'shadow':
				out.push({ label: m.practiceVideoRecapLine(), text: prompt.text ?? '', italic: true, range: [item.tokenStart, item.tokenEnd] });
				if (item.pronScore >= 0) {
					out.push({ label: m.practiceVideoRecapPronunciation(), text: String(item.pronScore) });
				}
				return [...out, ...seenIn];
			case 'dictation':
				out.push({ label: m.practiceVideoRecapLine(), text: answer.text ?? '', italic: true, range: [item.tokenStart, item.tokenEnd] });
				out.push({
					label: m.practiceRecapDetailWrote(),
					text: said || m.practiceRecapNoAnswer(),
					wrong
				});
				return [...out, ...seenIn];
			case 'recognition':
			case 'comprehension': {
				const options = prompt.options ?? [];
				const chosen = said === '' ? '' : (options[Number(said)] ?? '');
				const right = answer.correct === undefined ? '' : (options[Number(answer.correct)] ?? '');
				out.push({
					label: m.practiceRecapDetailPrompt(),
					text: (item.kind === 'recognition' ? prompt.word : prompt.instruction) ?? '',
					italic: true
				});
				out.push({
					label: m.practiceRecapDetailAnswer(),
					text: chosen || m.practiceRecapNoAnswer(),
					wrong,
					fix: wrong ? right : undefined
				});
				return item.kind === 'comprehension' ? [...out, ...seenIn] : out;
			}
			case 'meaning':
				out.push({
					label: m.practiceRecapDetailPrompt(),
					text: item.surface || prompt.word || '',
					italic: true,
					range: item.surface ? [item.tokenStart, item.tokenEnd] : undefined
				});
				out.push({
					label: m.practiceRecapDetailWrote(),
					text: said || m.practiceRecapNoAnswer(),
					wrong,
					fix: wrong ? answer.translation : undefined
				});
				return [...out, ...seenIn];
			case 'cloze':
				out.push({
					label: m.practiceRecapDetailPrompt(),
					text: `${prompt.before ?? ''}___${prompt.after ?? ''}`,
					italic: true,
					range:
						prompt.audio_start !== undefined && prompt.audio_end !== undefined
							? [prompt.audio_start, prompt.audio_end]
							: undefined,
					blank: item.tokenStart
				});
				out.push({
					label: m.practiceRecapDetailWrote(),
					text: said || m.practiceRecapNoAnswer(),
					wrong,
					fix: wrong ? answer.text : undefined
				});
				return [...out, ...seenIn];
			case 'use': {
				out.push({
					label: m.practiceRecapDetailWrote(),
					text: said || m.practiceRecapNoAnswer(),
					learner: learnerSlice(said, response?.tokens) ?? undefined
				});
				const coach =
					item.attemptStatus === 'pending'
						? m.practiceProductionPending()
						: item.attemptStatus === 'failed'
							? m.practiceProductionFailed()
							: item.feedback;
				if (response?.correction) {
					out.push({ label: m.practiceRecapDetailShouldBe(), text: response.correction, italic: true });
				}
				if (coach) out.push({ label: m.practiceRecapDetailCoach(), text: coach });
				return out;
			}
		}
		return out;
	}

	// Missed rows and written sentences (for the coach's feedback) open by
	// default; re-seeded only when the rail switches sets.
	let open = $state<Set<string>>(new Set());
	let seededFor: string | undefined;
	$effect(() => {
		const id = summary.setId;
		if (id === seededFor) return;
		seededFor = id;
		open = new Set(
			untrack(() =>
				items.filter((item) => missed(item) || (item.kind === 'use' && item.attemptStatus !== '')).map((item) => item.id)
			)
		);
	});
	const openCount = $derived(open.size);
	function toggle(id: string) {
		const next = new Set(open);
		if (next.has(id)) next.delete(id);
		else next.add(id);
		open = next;
	}
	function toggleFromHeader(event: MouseEvent, id: string) {
		if ((event.target as HTMLElement).closest('a, button')) return;
		toggle(id);
	}
	function setAll(on: boolean) {
		open = on ? new Set(items.map((item) => item.id)) : new Set();
	}

	const arcItems = $derived<ArcItem[]>(
		summary.items.map((i) => ({ section: i.section, completed: true, outcome: i.outcome }))
	);

	let showTranslation = $state(false);
	// Each practiced word's tier, by token position, so the passage can underline
	// it in place (and keep its hover card).
	const tierByPosition = $derived(
		new Map(
			items.filter((item) => isWordItem(item) && item.surface !== '').map((item) => [item.tokenStart, item.strengthTo || 'new'])
		)
	);
	const practicedStyle = (token: { position: number }) => {
		const tier = tierByPosition.get(token.position);
		return tier
			? `text-decoration: underline; text-decoration-thickness: 2px; text-underline-offset: 4px; text-decoration-color: var(${statusColorVar(tier)})`
			: undefined;
	};
	const passage = $derived(
		passageSegments(
			recap.excerpt,
			items
				.filter((item) => isWordItem(item) && item.surface !== '')
				.map((item) => ({ surface: item.surface, tier: item.strengthTo || 'new' }))
		)
	);

	const words = $derived(recap.words);
	// RecapWord carries no id; its practice items do, so link through those.
	const userWordIdByLemma = $derived(
		new Map(items.filter((item) => isWordItem(item) && item.userWordId !== '').map((item) => [item.lemma, item.userWordId]))
	);
	// Adaptive sets: roster words that ran out of attempts or cards.
	const unfinishedLemmas = $derived(
		new Set(recap.roster.filter((w) => w.status === 'unfinished').map((w) => w.lemma))
	);
	function isRetry(item: { promptJson: string }): boolean {
		try {
			return JSON.parse(item.promptJson)?.again === true;
		} catch {
			return false;
		}
	}
	const savedCount = $derived(words.filter((w) => w.newlySaved).length);
	const movedCount = $derived(
		words.filter((w) => !w.newlySaved && tierDirection(w.strengthFrom, w.strengthTo) === 'up').length
	);

	const timeFmt = $derived(
		new Intl.DateTimeFormat(getLocale(), {
			hour: '2-digit',
			minute: '2-digit',
			hour12: false,
			timeZone: data.timezone
		})
	);
	function durationLabel(seconds: number): string {
		if (seconds <= 0) return '';
		const mins = Math.floor(seconds / 60);
		const secs = seconds % 60;
		return mins > 0 ? `${mins}m ${secs}s` : `${secs}s`;
	}

	// --- chain: this set -> the video's next undone excerpt -----------------
	const next = $derived(recap.nextExcerpt);
	let nextForm: HTMLFormElement | undefined = $state();
	function onKeydown(event: KeyboardEvent) {
		const target = event.target as HTMLElement | null;
		if (event.key !== 'Enter' || event.defaultPrevented || !nextForm) return;
		if (target && target.closest('input, textarea, button, a, [contenteditable="true"]')) return;
		event.preventDefault();
		nextForm.requestSubmit();
	}
</script>

<svelte:window onkeydown={onKeydown} />

{#snippet blankMark()}___{/snippet}

<main class="recap">
	{#if summary.status === 'active'}
		<section class="head">
			<p class="missing">{m.practiceVideoRecapInProgress()}</p>
			<a class="open-at" href={`/practice/video/${summary.setId}`}>{m.practiceVideoRecapResume()}</a>
		</section>
	{:else}
		<section class="head">
			<div class="eyebrow-row">
				<p class="eyebrow">
					<b class="video-marker" style={`border-left-color:var(${passageColorVar(summary.textId)})`}></b>
					<span class="eyebrow-title">{summary.title}</span>
					<span class="eyebrow-time">
						{timeFmt.format(new Date(summary.createdAt))}
						{#if recap.durationSeconds > 0}
							· {durationLabel(recap.durationSeconds)}
						{/if}
					</span>
				</p>
				{#if hasAudio}
					<a class="open-at" href={atHref(summary.startMillis)}>
						{m.practiceVideoRecapOpenAt({ time: formatClock(summary.startMillis) })}
					</a>
				{/if}
			</div>

			<p class="score-line">
				<span class="score">{summary.correctCount}/{summary.gradedCount}</span>
				<span class="moved">↑{summary.movesUp}</span>
				{#if recap.pronScore >= 0}
					<span class="pron">
						{m.practiceVideoRecapPronunciation()}
						<span class="meter"><span style={`width:${recap.pronScore}%`}></span></span>
						<b>{recap.pronScore}</b>
					</span>
				{/if}
			</p>

			<div class="excerpt">
				<div class="excerpt-head">
					<span>
						{hasAudio
							? m.practiceVideoRecapExcerpt({ range: formatClockRange(summary.startMillis, summary.endMillis) })
							: m.practiceVideoEyebrow()}
					</span>
					{#if recap.translation}
						<button type="button" class="link-btn" onclick={() => (showTranslation = !showTranslation)}>
							{showTranslation ? m.practiceVideoRecapHideTranslation() : m.practiceVideoRecapShowTranslation()}
						</button>
					{/if}
				</div>
				{#snippet plainPassage()}{#each passage as segment, i (i)}{#if segment.tier}<span
								class="practiced"
								style={`text-decoration-color:var(${statusColorVar(segment.tier)})`}>{segment.text}</span
							>{:else}{segment.text}{/if}{/each}{/snippet}
				<p class="passage">
					<TargetText
						tokenStart={summary.tokenStart}
						tokenEnd={summary.tokenEnd}
						styleFor={practicedStyle}
						fallback={plainPassage}
					/>
				</p>
				{#if showTranslation}
					<p class="translation">{recap.translation}</p>
				{/if}
				{#if hasAudio}
					<AudioContextPlayer
						textId={summary.textId}
						tokenStart={summary.tokenStart}
						tokenEnd={summary.tokenEnd}
						preload={false}
					/>
				{/if}
			</div>

			<div class="chain">
				<div class="chain-side">
					<span class="chain-label">
						{hasAudio ? formatClockRange(summary.startMillis, summary.endMillis) : summary.title}
					</span>
					<SessionArc items={arcItems} size="chain" variant="historical" />
				</div>
				<span class="chain-arrow" aria-hidden="true">→</span>
				{#if next}
					<form
						method="POST"
						action={`${threadHref}?/startVideoPractice`}
						bind:this={nextForm}
						class="chain-form"
					>
						<input type="hidden" name="textId" value={summary.textId} />
						<input type="hidden" name="tokenStart" value={next.tokenStart} />
						<input type="hidden" name="tokenEnd" value={next.tokenEnd} />
						<button type="submit" class="chain-side chain-next">
							<span class="chain-label">
								<b class="video-marker" style={`border-left-color:var(${passageColorVar(summary.textId)})`}></b>
								{next.hasAudio
									? formatClockRange(next.startMillis, next.endMillis)
									: m.practiceVideoRecapNextExcerpt()}
								<kbd>↵</kbd>
								<span class="play">▶</span>
							</span>
							<SessionArc items={VIDEO_SET_SHAPE} size="chain" variant="empty" />
						</button>
					</form>
				{:else}
					<span class="chain-done" title={m.practiceVideoRecapAllDone()}>✓</span>
				{/if}
			</div>

			<div class="ledger">
				<div class="control-line">
					<span class="open-count">
						{openCount === 0
							? m.practiceRecapExerciseCount({ total: items.length })
							: m.practiceRecapOpenCount({ open: openCount, total: items.length })}
					</span>
					<div class="controls">
						<button
							type="button"
							class="control-btn"
							disabled={openCount === items.length}
							onclick={() => setAll(true)}>{m.practiceRecapExpandAll()}</button
						>
						<span class="sep" aria-hidden="true">·</span>
						<button
							type="button"
							class="control-btn"
							disabled={openCount === 0}
							onclick={() => setAll(false)}>{m.practiceRecapCollapseAll()}</button
						>
					</div>
				</div>

				{#each items as item (item.id)}
					{@const isOpen = open.has(item.id)}
					{@const mark = rowMark(item)}
					{@const detailId = `recap-detail-${item.id}`}
					{@const word = isWordItem(item)}
					<div class="exercise-row" class:open={isOpen}>
						<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
						<div class="row-header" onclick={(event) => toggleFromHeader(event, item.id)}>
							<span class="c-mark" class:up={mark === 'up'} class:wrong={mark === 'wrong'}>
								{#if mark === 'up'}↑{:else if mark === 'wrong'}✕{/if}
							</span>
							<span class="c-word">
								{#if word}
									<VocabWord lemma={item.lemma} userWordId={item.userWordId} tone={mark === 'wrong' ? 'missed' : 'default'} />
								{:else}
									<span class="row-text" class:missed={mark === 'wrong'}>{rowText(item)}</span>
								{/if}
								{#if hasAudio && item.startMillis >= 0}
									<a class="ts" href={atHref(item.startMillis)}>▶ {formatClock(item.startMillis)}</a>
								{/if}
							</span>
							<button
								type="button"
								class="row-toggle"
								aria-expanded={isOpen}
								aria-controls={detailId}
								onclick={() => toggle(item.id)}
							>
								<span class="c-exercise ex-type" class:production={item.kind === 'use'}
									>{videoKindLabel(item.kind)}{#if isRetry(item)}<span class="again">
											· {m.practiceVideoAgain()}</span
										>{/if}</span
								>
								<span class="c-result">
									{#if item.kind === 'shadow' && item.pronScore >= 0}
										<span class="mini-meter"><span style={`width:${item.pronScore}%`}></span></span>
										<b class="pron-score">{item.pronScore}</b>
									{:else if item.kind === 'use' && item.productionPoints >= 0}
										<span class="points">{item.productionPoints} / 5</span>
									{:else if word && item.strengthTo}
										<StrengthChip status={item.strengthTo} />
									{/if}
								</span>
								<span class="c-caret caret" class:open={isOpen} aria-hidden="true">▸</span>
							</button>
						</div>

						{#if isOpen}
							<div class="detail" id={detailId}>
								{#each details(item) as d, i (i)}
									<span class="label">{d.label}</span>
									<div class="detail-value">
										{#if d.at !== undefined}
											<a class="hear" href={atHref(d.at)}>
												{m.practiceVideoRecapHearAgain({ time: formatClock(d.at) })}
											</a>
										{:else}
											<span class:italic={d.italic} class:ans-wrong={d.wrong}
												>{#if d.learner}<TargetText source={d.learner} />{:else if d.range}<TargetText
														tokenStart={d.range[0]}
														tokenEnd={d.range[1]}
														slots={d.blank === undefined ? {} : { [d.blank]: blankMark }}
														fallback={d.text}
													/>{:else}{d.text}{/if}</span
											>
											{#if d.fix}
												<span class="ans-correct">{d.fix}</span>
											{/if}
										{/if}
									</div>
								{/each}
							</div>
						{/if}
					</div>
				{/each}
			</div>
		</section>

		{#if words.length > 0}
			<section class="words">
				<div class="words-head">
					<span class="words-title">{m.practiceVideoRecapWordsHeading()}</span>
					<span class="words-counts">
						{m.practiceVideoRecapWordsCounts({ saved: savedCount, moved: movedCount })}
					</span>
				</div>
				{#each words as w (w.lemma)}
					<div class="word-row">
						<span class="word-main">
							<VocabWord
								lemma={w.lemma}
								gloss={w.gloss}
								userWordId={userWordIdByLemma.get(w.lemma) ?? ''}
								textId={summary.textId}
							/>
							{#if unfinishedLemmas.has(w.lemma)}
								<span class="keep-practicing">{m.practiceVideoRosterKeepPracticing()}</span>
							{/if}
						</span>
						<span class="word-chips">
							{#if w.newlySaved}
								<StrengthChip status="new" label={m.practiceVideoRecapNewSaved()} />
							{:else if w.strengthTo}
								<span class="from"><StrengthChip status={w.strengthFrom} /></span>
								<span class="chip-arrow">→</span>
								<StrengthChip status={w.strengthTo} />
							{/if}
						</span>
					</div>
				{/each}
			</section>
		{/if}
	{/if}
</main>

<style>
	.recap {
		--dim: color-mix(in srgb, var(--sub-color) 35%, var(--text-color));
		--rule: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
		max-width: 58rem;
		margin: 0 auto;
		padding: 2.75rem 2.25rem 3rem;
		background: var(--bg-color);
	}

	.head {
		display: flex;
		flex-direction: column;
		gap: 1.125rem;
		padding: 1.75rem 1.875rem 1.375rem;
		border: 1px solid var(--main-color);
		background: color-mix(in srgb, var(--sub-alt-color) 42%, var(--bg-color));
	}

	.eyebrow-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
	}

	.eyebrow {
		margin: 0;
		display: flex;
		align-items: center;
		gap: 0.5rem;
		min-width: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.eyebrow-title {
		overflow: hidden;
		color: var(--text-color);
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.eyebrow-time {
		white-space: nowrap;
	}

	.video-marker {
		width: 0;
		height: 0;
		flex: none;
		border-top: 4.5px solid transparent;
		border-bottom: 4.5px solid transparent;
		border-left: 8px solid var(--sub-color);
	}

	.open-at {
		flex: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--main-color);
		text-underline-offset: 3px;
	}

	.score-line {
		margin: 0;
		display: flex;
		align-items: baseline;
		gap: 1rem;
	}

	.score {
		font-family: var(--font-display);
		font-size: var(--text-hero);
		line-height: 1;
	}

	.moved {
		font-family: var(--font-mono);
		font-size: var(--text-body);
		font-weight: 600;
		color: var(--success-color);
	}

	.pron {
		margin-left: auto;
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--dim);
	}

	.pron b {
		font-weight: 600;
		color: var(--success-color);
	}

	.meter,
	.mini-meter {
		position: relative;
		overflow: hidden;
		background: var(--rule);
	}

	.meter {
		width: 72px;
		height: 5px;
		border-radius: var(--radius-xs);
	}

	.mini-meter {
		width: 30px;
		height: 4px;
		border-radius: var(--radius-xs);
	}

	.meter span,
	.mini-meter span {
		position: absolute;
		inset: 0 auto 0 0;
		border-radius: inherit;
		background: var(--success-color);
	}

	.excerpt {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		padding: 1rem 1.125rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
	}

	.excerpt-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.75rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--main-color);
	}

	.link-btn {
		padding: 0;
		border: 0;
		border-bottom: 1px solid transparent;
		background: none;
		font: inherit;
		letter-spacing: inherit;
		text-transform: inherit;
		color: var(--main-color);
		cursor: pointer;
	}

	.link-btn:hover {
		border-bottom-color: currentColor;
	}

	.passage {
		margin: 0;
		font-size: var(--text-title-sm);
		line-height: 1.8;
		text-wrap: pretty;
	}

	.practiced {
		text-decoration: underline;
		text-decoration-thickness: 2px;
		text-underline-offset: 4px;
	}

	.translation {
		margin: 0;
		font-size: var(--text-body);
		line-height: 1.6;
		color: var(--sub-color);
	}

	.chain {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 28px minmax(0, 1fr);
		align-items: center;
		gap: 0.75rem;
	}

	.chain-form {
		display: contents;
	}

	.chain-side {
		display: flex;
		flex-direction: column;
		gap: 0.4375rem;
		padding: 0;
		border: 0;
		background: none;
		color: inherit;
		font: inherit;
		text-align: left;
	}

	.chain-label {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--main-color);
	}

	.chain-next {
		cursor: pointer;
	}

	.chain-next .chain-label {
		width: 100%;
	}

	.chain-next kbd {
		margin-left: auto;
		padding: 1px 5px;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-xs);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: color-mix(in srgb, var(--sub-color) 80%, var(--bg-color));
	}

	.chain-arrow {
		text-align: center;
		font-family: var(--font-mono);
		font-size: var(--text-body-md);
		color: var(--sub-color);
	}

	.chain-done {
		font-family: var(--font-mono);
		font-size: var(--text-body-md);
		font-weight: 600;
		color: var(--success-color);
	}

	.ledger {
		display: flex;
		flex-direction: column;
	}

	.control-line {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
		padding: 0 0 0.5rem;
	}

	.open-count {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 75%, var(--bg-color));
	}

	.controls {
		display: flex;
		align-items: baseline;
		gap: 0.75rem;
	}

	.control-btn {
		padding: 0;
		border: 0;
		border-bottom: 1px solid transparent;
		background: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--main-color);
		cursor: pointer;
	}

	.control-btn:hover:not(:disabled) {
		border-bottom-color: currentColor;
	}

	.control-btn:disabled {
		color: color-mix(in srgb, var(--sub-color) 55%, var(--bg-color));
		cursor: default;
	}

	.sep {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: color-mix(in srgb, var(--sub-color) 55%, var(--bg-color));
	}

	.exercise-row {
		border-bottom: 1px solid var(--rule);
	}

	.exercise-row.open {
		background: color-mix(in srgb, var(--sub-alt-color) 55%, var(--bg-color));
	}

	.row-header {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 0.5625rem 0.5rem 0.5625rem 0;
		cursor: pointer;
	}

	.row-header:hover {
		background: color-mix(in srgb, var(--main-color) 5%, transparent);
	}

	.c-mark {
		width: 18px;
		flex: 0 0 auto;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		font-weight: 600;
	}

	.c-mark.up {
		color: var(--success-color);
	}

	.c-mark.wrong {
		color: var(--error-color);
	}

	.c-word {
		flex: 1;
		min-width: 0;
		display: flex;
		align-items: baseline;
		gap: 0.5rem;
	}

	.row-text {
		overflow: hidden;
		font-size: var(--text-body);
		font-style: italic;
		text-overflow: ellipsis;
		white-space: nowrap;
	}


	.row-text.missed {
		color: var(--error-color);
	}

	.ts {
		flex: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
		text-decoration: none;
	}

	.ts:hover {
		color: var(--text-color);
	}

	.row-toggle {
		display: flex;
		flex: none;
		align-items: center;
		gap: 1rem;
		padding: 0;
		border: 0;
		background: none;
		font: inherit;
		color: inherit;
		text-align: left;
		cursor: pointer;
	}

	.row-toggle:focus-visible,
	.control-btn:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.c-exercise {
		width: 7rem;
		flex: 0 0 auto;
	}

	.ex-type {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.ex-type.production {
		color: var(--main-color);
	}

	.c-result {
		width: 5.25rem;
		flex: 0 0 auto;
		display: flex;
		align-items: center;
		gap: 0.375rem;
	}

	.pron-score {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		font-weight: 600;
		color: var(--success-color);
	}

	.points {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--main-color);
	}

	.c-caret {
		width: 0.75rem;
		flex: 0 0 auto;
	}

	.caret {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
		transition: transform 150ms ease;
	}

	.caret.open {
		transform: rotate(90deg);
	}

	.detail {
		display: grid;
		grid-template-columns: 5.5rem 1fr;
		gap: 0.5rem 1rem;
		margin: 0 0 1.125rem 2.125rem;
		padding: 0.875rem 0 0 1.125rem;
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 45%, var(--bg-color));
	}

	.label {
		padding-top: 0.25rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.detail-value {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0.375rem 0.875rem;
		font-size: var(--text-body);
		line-height: 1.6;
		text-wrap: pretty;
	}

	.italic {
		font-style: italic;
	}

	.ans-wrong {
		font-weight: 600;
		color: var(--error-color);
		text-decoration: underline wavy var(--error-color);
		text-underline-offset: 2px;
	}

	.ans-correct {
		font-weight: 600;
		color: var(--main-color);
	}

	.ans-correct::before {
		content: '\2192\00a0';
		font-weight: 400;
		color: var(--sub-color);
	}

	.hear {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--main-color);
	}

	.words {
		display: flex;
		flex-direction: column;
		gap: 0.625rem;
	}

	.words-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
		padding-bottom: 0.5rem;
		border-bottom: 1px solid var(--rule);
		font-family: var(--font-mono);
		text-transform: uppercase;
		letter-spacing: var(--tracking-label);
	}

	.words-title {
		font-size: var(--text-label-sm);
		color: var(--main-color);
	}

	.words-counts {
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.word-row {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 0.375rem 0;
	}

	.word-main {
		flex: 1;
		min-width: 0;
		display: flex;
		align-items: baseline;
		gap: 0.625rem;
	}




	.word-chips {
		flex: none;
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	.from {
		opacity: 0.6;
	}

	.chip-arrow {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.missing {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		color: var(--sub-color);
	}

	@media (max-width: 700px) {
		.recap {
			padding: 1.25rem 1rem calc(120px + env(safe-area-inset-bottom, 0));
		}

		.head {
			padding: 1.125rem;
		}

		.eyebrow-row {
			flex-wrap: wrap;
		}

		.pron {
			margin-left: 0;
		}

		.score-line {
			flex-wrap: wrap;
		}

		.chain {
			grid-template-columns: 1fr 20px 1fr;
			gap: 0.5rem;
		}

		.row-header {
			flex-wrap: wrap;
			gap: 0.375rem 0.75rem;
		}

		.row-toggle {
			flex: 1 1 auto;
			gap: 0.75rem;
		}

		.c-result {
			width: auto;
			margin-left: auto;
		}

		.detail {
			margin-left: 0;
			padding-left: 0.875rem;
			grid-template-columns: 1fr;
			gap: 0.25rem;
		}
	}

	.again {
		color: var(--error-color);
	}

	.keep-practicing {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--error-color);
	}
</style>
