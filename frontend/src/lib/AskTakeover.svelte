<script lang="ts">
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, selectedText } from '$lib/selection.svelte';

	let {
		content,
		tokens,
		threadTitle = ''
	}: { textId: string; content: string; tokens: Token[]; threadTitle?: string } = $props();

	const phrase = $derived(selectedText(content, tokens, selection.range));
	const suggestions = $derived([m.askSuggestion1(), m.askSuggestion2(), m.askSuggestion3()]);

	let draft = $state('');
	let sending = $state(false);
	let threadEl: HTMLDivElement | undefined = $state();

	function send(text?: string) {
		const q = (text ?? draft).trim();
		if (!q || sending) return;
		selection.pushMessage('you', q);
		draft = '';
		sending = true;
		// Mock tutor turn -- no chat backend yet (see plan Part C4).
		setTimeout(() => {
			selection.pushMessage('tutor', m.askTutorReply());
			sending = false;
		}, 400);
	}

	function onKeydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey) {
			e.preventDefault();
			send();
		}
	}

	// Keep the newest turn in view.
	$effect(() => {
		selection.thread.length;
		if (threadEl) threadEl.scrollTop = threadEl.scrollHeight;
	});

	// The reading column can be far taller than the viewport, so pin the
	// takeover to the viewport and align it to <main>'s horizontal box.
	let box = $state({ left: 0, width: 0 });
	$effect(() => {
		const main = document.querySelector('main');
		if (!main) return;
		const update = () => {
			const r = main.getBoundingClientRect();
			box = { left: r.left, width: r.width };
		};
		update();
		window.addEventListener('resize', update);
		window.addEventListener('scroll', update, true);
		return () => {
			window.removeEventListener('resize', update);
			window.removeEventListener('scroll', update, true);
		};
	});
</script>

<div
	class="takeover"
	data-selection-ui
	role="dialog"
	aria-modal="true"
	aria-label={m.selectionActionAsk()}
	style="left: {box.left}px; width: {box.width}px"
>
	<div class="header">
		<div class="hrow">
			<p class="eyebrow">{m.askEyebrow({ title: threadTitle })}</p>
			<button type="button" class="back" onclick={() => selection.closeAsk()}>
				{m.backToText()} ×
			</button>
		</div>
		<p class="pinned">{phrase}</p>
	</div>

	<div class="thread" bind:this={threadEl}>
		{#if selection.thread.length === 0}
			<p class="empty">{m.askEmptyPrompt()}</p>
		{:else}
			{#each selection.thread as msg, i (i)}
				<div class="msg">
					<p class="role">{msg.role === 'you' ? m.askRoleYou() : m.askRoleTutor()}</p>
					<p class={msg.role === 'you' ? 'question' : 'answer'}>{msg.text}</p>
				</div>
			{/each}
		{/if}
	</div>

	<div class="composer">
		<div class="suggest">
			<span class="slabel">
				{selection.thread.length === 0 ? m.askTryLabel() : m.askFollowUpLabel()}
			</span>
			<div class="pills">
				{#each suggestions as s (s)}
					<button type="button" class="pill" onclick={() => send(s)} disabled={sending}>{s}</button>
				{/each}
			</div>
		</div>
		<div class="inputrow">
			<input
				class="field"
				placeholder={m.askPlaceholder()}
				bind:value={draft}
				onkeydown={onKeydown}
			/>
			<button
				type="button"
				class="send"
				onclick={() => send()}
				disabled={sending || draft.trim() === ''}
			>
				{m.askSend()}
			</button>
		</div>
	</div>
</div>

<style>
	.takeover {
		position: fixed;
		top: 0;
		bottom: 0;
		z-index: 38;
		display: flex;
		flex-direction: column;
		background: var(--bg-color);
		animation: sel-take-in 180ms ease;
	}

	.header {
		flex: 0 0 auto;
		padding: 22px 40px 18px;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.hrow {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 12px;
	}

	.eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.back {
		border: none;
		background: none;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		cursor: pointer;
	}

	.pinned {
		margin: 12px 0 0;
		max-width: 620px;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 18px;
		line-height: 1.45;
		color: color-mix(in srgb, var(--text-color) 80%, var(--bg-color));
	}

	.thread {
		flex: 1 1 auto;
		min-height: 0;
		overflow-y: auto;
		padding: 26px 40px;
		display: flex;
		flex-direction: column;
		gap: 22px;
	}

	.empty {
		margin: 0;
		max-width: 520px;
		font-family: var(--font-display);
		font-size: 24px;
		line-height: 1.4;
		color: var(--sub-color);
	}

	.msg {
		max-width: 620px;
	}

	.role {
		margin: 0 0 6px;
		font-family: var(--font-mono);
		font-size: 9.5px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.question {
		margin: 0;
		font-family: var(--font-display);
		font-size: 21px;
		font-weight: 500;
		line-height: 1.35;
		color: var(--text-color);
	}

	.answer {
		margin: 0;
		font-family: var(--font-body);
		font-size: 16px;
		line-height: 1.7;
		color: color-mix(in srgb, var(--text-color) 80%, var(--bg-color));
	}

	.composer {
		flex: 0 0 auto;
		padding: 16px 40px 24px;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
		background: color-mix(in srgb, var(--sub-alt-color) 60%, var(--bg-color));
	}

	.suggest {
		display: flex;
		align-items: center;
		gap: 10px;
		max-width: 660px;
		flex-wrap: wrap;
	}

	.slabel {
		flex: 0 0 auto;
		font-family: var(--font-mono);
		font-size: 9.5px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.pills {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}

	.pill {
		padding: 4px 11px;
		border: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
		border-radius: 999px;
		background: none;
		color: color-mix(in srgb, var(--text-color) 80%, var(--bg-color));
		font-family: var(--font-body);
		font-size: 13.5px;
		cursor: pointer;
	}

	.pill:disabled {
		opacity: 0.5;
		cursor: default;
	}

	.inputrow {
		display: flex;
		gap: 8px;
		margin-top: 14px;
		max-width: 660px;
	}

	.field {
		flex: 1;
		padding: 11px 13px;
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		background: var(--bg-color);
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: 15px;
	}

	.send {
		padding: 0 18px;
		border: 1px solid var(--main-color);
		border-radius: 4px;
		background: var(--main-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		cursor: pointer;
	}

	.send:disabled {
		opacity: 0.55;
		cursor: default;
	}

	.back:focus-visible,
	.pill:focus-visible,
	.field:focus-visible,
	.send:focus-visible {
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
	}

	@keyframes sel-take-in {
		from {
			opacity: 0;
			transform: translateY(4px);
		}
		to {
			opacity: 1;
			transform: none;
		}
	}
</style>
