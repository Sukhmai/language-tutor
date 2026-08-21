<script lang="ts">
	import { invalidate } from '$app/navigation';

	type Question = { id: string; position: number; prompt: string };
	type Answer = { questionId: string; answer: string };
	type Grade = { questionId: string; score: number; feedback: string; correction: string; evidence: string };
	type Attempt = { id: string; status: string; answers: Answer[]; grades: Grade[]; failureMessage: string };
	type Session = { generationStatus: string; failureMessage: string; questions: Question[]; attempt?: Attempt };

	let { threadId, initialSession = null }: { threadId: string; initialSession?: Session | null } = $props();
	let session = $state<Session | null>(initialSession);
	let answers = $state<Record<string, string>>({});
	let busy = $state(false);
	let error = $state('');

	$effect(() => {
		answers = Object.fromEntries((session?.attempt?.answers ?? []).map((answer) => [answer.questionId, answer.answer]));
	});
	const shouldPoll = $derived(session?.generationStatus === 'queued' || session?.generationStatus === 'generating' || session?.attempt?.status === 'grading');
	const grades = $derived(Object.fromEntries((session?.attempt?.grades ?? []).map((grade) => [grade.questionId, grade])) as Record<string, Grade>);

	async function refresh() {
		const response = await fetch(`/thread/${threadId}/comprehension`, { cache: 'no-store' });
		if (response.ok) session = ((await response.json()) as { session: Session | null }).session;
	}
	$effect(() => {
		if (!shouldPoll) return;
		void refresh();
		const timer = window.setInterval(() => void refresh(), 2000);
		return () => window.clearInterval(timer);
	});
	function payload(): Answer[] { return (session?.questions ?? []).map((q) => ({ questionId: q.id, answer: answers[q.id] ?? '' })); }
	async function act(action: string, includeAnswers = false) {
		if (busy) return;
		busy = true; error = '';
		try {
			const response = await fetch(`/thread/${threadId}/comprehension`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ action, attemptId: session?.attempt?.id, answers: includeAnswers ? payload() : undefined, questionCount: 5 }) });
			const data = (await response.json()) as { session?: Session; error?: string };
			if (!response.ok || data.error) throw new Error(data.error ?? 'Request failed');
			session = data.session ?? session;
			void invalidate('app:threads');
		} catch (err) { error = err instanceof Error ? err.message : 'Could not update comprehension practice.'; }
		finally { busy = false; }
	}
</script>

<section class="comprehension" aria-labelledby="comprehension-heading">
	<p class="eyebrow">Practice</p>
	<h2 id="comprehension-heading">Comprehension questions</h2>
	{#if session === null}
		<p class="hint">Test what you understood with five questions based on this material.</p>
		<button class="action" onclick={() => act('create')} disabled={busy}>Generate questions</button>
	{:else if session.generationStatus === 'queued' || session.generationStatus === 'generating'}
		<p class="hint" aria-live="polite">Writing your questions…</p>
	{:else if session.generationStatus === 'failed'}
		<p class="error">{session.failureMessage || 'Question generation did not finish.'}</p>
		<button class="action" onclick={() => act('retry-generation')} disabled={busy}>Try again</button>
	{:else if session.attempt}
		{#if session.attempt.status === 'grading'}<p class="hint" aria-live="polite">Reviewing your answers…</p>{/if}
		<form onsubmit={(event) => { event.preventDefault(); void act('submit', true); }}>
			{#each session.questions as question (question.id)}
				{@const grade = grades[question.id]}
				<div class="question">
					<label for={`question-${question.id}`}><span>{question.position}.</span> {question.prompt}</label>
					<textarea id={`question-${question.id}`} bind:value={answers[question.id]} disabled={session.attempt.status !== 'draft' || busy}></textarea>
					{#if grade}
						<div class="grade"><p><strong>{grade.score}/3</strong> · {grade.feedback}</p><p><strong>Model answer:</strong> {grade.correction}</p><p class="evidence">{grade.evidence}</p></div>
					{/if}
				</div>
			{/each}
			{#if session.attempt.status === 'draft'}
				<div class="controls"><button type="button" class="secondary" onclick={() => act('save', true)} disabled={busy}>Save draft</button><button type="submit" class="action" disabled={busy}>Submit answers</button></div>
			{:else if session.attempt.status === 'graded' || session.attempt.status === 'failed'}
				<button type="button" class="secondary" onclick={() => act('retry-attempt')} disabled={busy}>Try again</button>
			{/if}
		</form>
	{/if}
	{#if error}<p class="error" role="alert">{error}</p>{/if}
</section>

<style>
	.comprehension { margin-top: 3.5rem; padding-top: 2rem; border-top: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent); }
	.eyebrow { margin: 0 0 .35rem; font-family: var(--font-mono); font-size: .68rem; letter-spacing: .12em; text-transform: uppercase; color: var(--sub-color); }
	h2 { margin: 0; font-family: var(--font-display); font-size: 1.35rem; font-weight: 500; }
	.hint, .error { margin: 1rem 0; line-height: 1.55; }.hint { color: var(--sub-color); }.error { color: var(--error-color); }
	form { display: flex; flex-direction: column; gap: 1.5rem; margin-top: 1.35rem; }.question { display: flex; flex-direction: column; gap: .55rem; }
	label { line-height: 1.5; }label span { color: var(--main-color); font-family: var(--font-mono); font-size: .8rem; }
	textarea { min-height: 5.5rem; resize: vertical; padding: .7rem .8rem; border: 1px solid var(--sub-color); border-radius: 5px; color: var(--text-color); background: var(--sub-alt-color); font: inherit; line-height: 1.5; }textarea:focus { outline: none; border-color: var(--main-color); }
	.controls { display: flex; gap: .75rem; }.action, .secondary { border-radius: 4px; padding: .65rem .9rem; cursor: pointer; font-family: var(--font-mono); font-size: .72rem; letter-spacing: .07em; text-transform: uppercase; }.action { border: 1px solid var(--main-color); background: var(--main-color); color: var(--bg-color); }.secondary { border: 1px solid var(--sub-color); background: transparent; color: var(--text-color); }.action:disabled, .secondary:disabled { opacity: .5; cursor: wait; }
	.grade { margin-top: .15rem; padding: .75rem .85rem; border-left: 2px solid var(--main-color); background: color-mix(in srgb, var(--sub-alt-color) 70%, transparent); }.grade p { margin: 0; font-size: .9rem; line-height: 1.55; }.grade p + p { margin-top: .3rem; }.evidence { color: var(--sub-color); font-style: italic; }
</style>
