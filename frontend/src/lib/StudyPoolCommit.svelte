<script lang="ts">
	// Commit control for the words staged in the study panel. It lives in the
	// panel footer rather than beside the staging card because the report
	// region scrolls: a long enough list would push its own commit button out
	// of reach.
	//
	// It reads the staged keys off the studyReport singleton, which is also how
	// TextReport (which stages them) and HoverToken (which marks staged words
	// in the passage) see them.
	import { deserialize } from '$app/forms';
	import { invalidate } from '$app/navigation';
	import { m } from '$lib/paraglide/messages.js';
	import { studyReport } from '$lib/studyReport.svelte';
	import { buildLexemeIndex, type TokenLocation } from '$lib/textReport';

	// inSheet: rendered in the mobile bottom sheet's commit slot, where the
	// 1100px display:none must not apply and the button grows to a touch target.
	let { inSheet = false }: { inSheet?: boolean } = $props();

	type CommitTarget = TokenLocation & { key: string };

	let committing = $state(false);
	let undoing = $state(false);
	let errorMessage = $state('');
	let announcement = $state('');
	// The payload undo needs: what was sent, and which keys to put back.
	let lastCommit = $state<{ targets: CommitTarget[]; count: number } | null>(null);

	const stagedKeys = $derived(studyReport.poolKeys);
	const busy = $derived(committing || undoing);

	/**
	 * Resolve staged keys to the token positions the save RPC wants -- the
	 * *first* occurrence of each, matching what tapping the word in the passage
	 * would have done.
	 *
	 * Built on demand rather than in a $derived on purpose: buildLexemeIndex
	 * walks every token in the thread, and TextReport already does that once
	 * per change. Doing it again reactively would double that cost on every
	 * save, for a value only a click needs.
	 */
	function resolveTargets(keys: string[]): CommitTarget[] {
		const { occurrenceLocations } = buildLexemeIndex(studyReport.slots);
		return keys
			.map((key) => {
				const location = occurrenceLocations.get(key)?.[0];
				return location ? { ...location, key } : null;
			})
			.filter((target): target is CommitTarget => target !== null);
	}

	async function commit() {
		if (busy || stagedKeys.length === 0) return;
		const batch = resolveTargets(stagedKeys);
		if (batch.length === 0) return;
		committing = true;
		errorMessage = '';
		lastCommit = null;

		const formData = new FormData();
		formData.set(
			'targets',
			JSON.stringify(batch.map(({ textId, tokenPosition }) => ({ textId, tokenPosition })))
		);

		try {
			const response = await fetch('?/saveWords', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') throw new Error('bulk save failed');

			const saved = (result.data as { saved?: TokenLocation[] }).saved ?? [];
			const failedCount = (result.data as { failedCount?: number }).failedCount ?? 0;
			const savedLocations = new Set(saved.map((t) => `${t.textId}:${t.tokenPosition}`));
			const confirmed = batch.filter((target) =>
				savedLocations.has(`${target.textId}:${target.tokenPosition}`)
			);
			for (const target of confirmed) studyReport.applySenseStatus(target.key, 'new');

			studyReport.clearPool();
			lastCommit = { targets: confirmed, count: confirmed.length };
			announcement = m.studyWordsAdded({ count: confirmed.length });
			await invalidate('app:dueCount');
			if (failedCount > 0) errorMessage = m.studyUnknownAddPartialError({ count: failedCount });
			// Restock so the reader can keep going without re-picking a preset.
			studyReport.requestRefill();
		} catch {
			errorMessage = m.studyUnknownAddError();
		} finally {
			committing = false;
		}
	}

	/**
	 * Undo fans the singular `?/unsaveWord` out over the batch rather than
	 * using a bulk counterpart, because none exists -- the vocab service has
	 * SaveWord and RemoveWord and no batch variants. Best-effort: whatever came
	 * back is staged again, the rest is reported.
	 */
	async function undo() {
		const commitToUndo = lastCommit;
		if (busy || !commitToUndo) return;
		undoing = true;
		errorMessage = '';

		const results = await Promise.all(
			commitToUndo.targets.map(async (target) => {
				const formData = new FormData();
				formData.set('textId', target.textId);
				formData.set('tokenPosition', String(target.tokenPosition));
				try {
					const response = await fetch('?/unsaveWord', { method: 'POST', body: formData });
					const result = deserialize(await response.text());
					if (result.type !== 'success') return null;
					return target;
				} catch {
					return null;
				}
			})
		);

		const restored = results.filter((target): target is CommitTarget => target !== null);
		for (const target of restored) studyReport.applySenseStatus(target.key, undefined);
		studyReport.setPool(restored.map((target) => target.key));
		announcement = '';
		lastCommit = null;
		if (restored.length !== commitToUndo.targets.length) errorMessage = m.studyUndoError();
		await invalidate('app:dueCount');
		undoing = false;
	}
</script>

{#if stagedKeys.length > 0 || lastCommit}
	<div class="commit-bar" class:in-sheet={inSheet}>
		<p class="visually-hidden" role="status" aria-live="polite">{announcement}</p>

		{#if lastCommit}
			<div class="undo-strip">
				<span class="undo-count">{m.studyWordsAdded({ count: lastCommit.count })}</span>
				<button type="button" class="undo" disabled={busy} onclick={() => void undo()}>
					{undoing ? m.studyUndoing() : m.studyUndo()}
				</button>
			</div>
		{/if}

		{#if errorMessage}
			<p class="commit-error" role="alert">{errorMessage}</p>
		{/if}

		<button
			type="button"
			class="commit"
			disabled={busy || stagedKeys.length === 0}
			onclick={() => void commit()}
		>
			{committing ? m.studyAddWordsBusy() : m.studyAddWords({ count: stagedKeys.length })}
		</button>
	</div>
{/if}

<style>
	.commit-bar {
		position: relative;
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		padding: 0.75rem 1.125rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
		/* Same "one step down from the panel" ground the action strip uses. */
		background: color-mix(in srgb, var(--sub-alt-color) 91%, black);
	}

	.commit {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		padding: 0.6875rem 0.75rem;
		border: 1px solid var(--main-color);
		border-radius: 4px;
		background: var(--main-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: 0.6875rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		cursor: pointer;
	}

	.commit:hover:not(:disabled) {
		background: color-mix(in srgb, var(--main-color) 88%, var(--bg-color));
	}

	.commit:disabled {
		border-color: var(--sub-color);
		background: var(--sub-color);
		cursor: default;
	}

	.undo-strip {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0.5625rem 0.8125rem;
		border: 1px solid color-mix(in srgb, var(--label-number) 40%, transparent);
		border-radius: 5px;
		background: color-mix(in srgb, var(--label-number) 14%, transparent);
		animation: undo-in 150ms ease;
	}

	@keyframes undo-in {
		from {
			opacity: 0;
		}
		to {
			opacity: 1;
		}
	}

	.undo-count {
		color: var(--label-number);
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}

	.undo {
		padding: 0;
		border: none;
		background: none;
		color: var(--main-color);
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		text-decoration: underline;
		cursor: pointer;
	}

	.undo:disabled {
		color: var(--sub-color);
		cursor: wait;
	}

	.commit-error {
		margin: 0;
		color: var(--error-color);
		font-family: var(--font-body);
		font-size: 0.75rem;
	}

	.visually-hidden {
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

	/* Goes with the report: at the icon rail there is nothing to stage. The
	   in-sheet copy (mobile bottom sheet) keeps it -- that is its home. */
	@media (max-width: 1100px) {
		.commit-bar:not(.in-sheet) {
			display: none;
		}
	}

	.commit-bar.in-sheet {
		padding: 10px 12px;
		background: color-mix(in srgb, var(--sub-alt-color) 91%, black);
	}

	.commit-bar.in-sheet .commit {
		width: 100%;
		min-height: 48px;
		font-size: 11px;
	}
</style>
