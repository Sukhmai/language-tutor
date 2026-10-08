<script lang="ts">
	import { ensureSession } from '$lib/ensureSession';
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import ExitControl from '$lib/ExitControl.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, selectedText } from '$lib/selection.svelte';
	import Button from '$lib/ui/Button.svelte';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';

	let {
		textId,
		content,
		tokens,
		threadTitle = ''
	}: { textId: string; content: string; tokens: Token[]; threadTitle?: string } = $props();

	const phrase = $derived(selectedText(content, tokens, selection.range));

	let draft = $state('');
	let sending = $state(false);
	let threadEl: HTMLDivElement | undefined = $state();

	// One conversation per open takeover. The token carries the (server-side
	// only) agent id. One short-lived stream per turn: Omnara resets an idle
	// SSE stream after a few seconds, so we open a fresh one on each send and
	// close it when the turn's `done` arrives.
	let conversationToken: string | null = null;
	let es: EventSource | null = null;
	let partial = ''; // accumulated text of the tutor turn in flight
	let lastSeq = 0; // highest Omnara event sequence seen, for stream resume

	function closeStream() {
		es?.close();
		es = null;
	}

	function openStream() {
		if (!conversationToken) return;
		closeStream();
		es = new EventSource(
			`/api/text/${encodeURIComponent(textId)}/ask/stream` +
				`?conversation=${encodeURIComponent(conversationToken)}&after=${lastSeq}`
		);
		es.addEventListener('message', (e) => {
			let d: { text?: string; replace?: boolean; seq?: number };
			try {
				d = JSON.parse(e.data);
			} catch {
				return;
			}
			if (typeof d.seq === 'number' && d.seq > lastSeq) lastSeq = d.seq;
			partial = d.replace ? (d.text ?? '') : partial + (d.text ?? '');
			selection.setLastTutor(partial);
		});
		es.addEventListener('done', (e) => {
			try {
				const d = JSON.parse((e as MessageEvent).data);
				if (typeof d?.seq === 'number' && d.seq > lastSeq) lastSeq = d.seq;
			} catch {
				/* done may carry no seq */
			}
			partial = '';
			sending = false;
			closeStream();
		});
		es.addEventListener('error', (e) => {
			// A server-sent `event: error` carries a data payload; a bare
			// connection blip does not -- leave those for EventSource's own
			// retry (the server replays from ?after=lastSeq).
			const data = (e as MessageEvent).data;
			if (typeof data === 'string' && data) {
				let msg = m.askError();
				try {
					msg = JSON.parse(data).message || msg;
				} catch {
					/* keep default */
				}
				selection.setLastTutor(msg);
				partial = '';
				sending = false;
				closeStream();
			}
		});
	}

	async function send() {
		const q = draft.trim();
		if (!q || sending) return;
		selection.pushMessage('you', q);
		draft = '';
		sending = true;
		partial = '';

		// Asking is a first-time visitor's first real action: give them their
		// user (and their copy of this text) before talking to the tutor. The
		// textId prop follows the reader onto that copy.
		try {
			await ensureSession();
		} catch {
			selection.setLastTutor(m.askError());
			sending = false;
			return;
		}

		const first = conversationToken === null;
		const range = selection.range;
		let path = `/api/text/${encodeURIComponent(textId)}/ask`;
		if (first && range) path += `?start=${range.lo}&end=${range.hi}`;
		const body = first ? { message: q } : { message: q, conversationToken };

		try {
			const r = await fetch(path, {
				method: 'POST',
				headers: { 'content-type': 'application/json' },
				body: JSON.stringify(body)
			});
			if (!r.ok) {
				const detail = await r.json().catch(() => null);
				selection.setLastTutor(detail?.message || m.askError());
				sending = false;
				return;
			}
			conversationToken = (await r.json()).conversationToken;
			openStream();
		} catch {
			selection.setLastTutor(m.askError());
			sending = false;
		}
	}

	// Close the stream when the takeover goes away (Exit, Escape,
	// selection cleared) or the component unmounts.
	$effect(() => {
		if (!selection.askOpen) closeStream();
	});
	$effect(() => () => closeStream());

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
	// takeover to the viewport and align it to the horizontal box between the rails (the layout's
	// center slot, not the narrower <main> reading column).
	let box = $state({ left: 0, width: 0 });
	$effect(() => {
		const column = document.querySelector('.center-slot') ?? document.querySelector('main');
		if (!column) return;
		const update = () => {
			const r = column.getBoundingClientRect();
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
			<Eyebrow>{m.askEyebrow({ title: threadTitle })}</Eyebrow>
			<ExitControl label={m.exitLabel()} onclick={() => selection.closeAsk()} />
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
		<div class="inputrow">
			<input
				class="field"
				placeholder={m.askPlaceholder()}
				bind:value={draft}
				onkeydown={onKeydown}
			/>
			<Button onclick={() => send()} disabled={sending || draft.trim() === ''}>
				{m.askSend()}
			</Button>
		</div>
	</div>
</div>

<style>
	.takeover {
		position: fixed;
		top: 0;
		bottom: 0;
		/* Above the mobile bottom nav and top bar (both z-index 40 / 25): this
		   is a modal takeover and must cover the app chrome, or the composer
		   ends up hidden behind the nav bar on mobile. */
		z-index: 50;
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

	.pinned {
		margin: 14px auto 0;
		max-width: 920px;
		text-align: center;
		font-family: var(--font-display);
		font-size: var(--text-title-lg);
		font-weight: 400;
		line-height: 1.35;
		color: var(--text-color);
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
		margin: 0 auto;
		max-width: 520px;
		text-align: center;
		font-family: var(--font-display);
		font-size: var(--text-title-md);
		line-height: 1.4;
		color: var(--sub-color);
	}

	.msg {
		max-width: 620px;
	}

	.role {
		margin: 0 0 6px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.question {
		margin: 0;
		font-family: var(--font-display);
		font-size: var(--text-title-md);
		font-weight: 500;
		line-height: 1.35;
		color: var(--text-color);
	}

	.answer {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body);
		line-height: 1.7;
		color: color-mix(in srgb, var(--text-color) 80%, var(--bg-color));
	}

	.composer {
		flex: 0 0 auto;
		padding: 16px 40px 24px;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
		background: color-mix(in srgb, var(--sub-alt-color) 60%, var(--bg-color));
	}

	.inputrow {
		display: flex;
		gap: 8px;
		max-width: 660px;
		margin: 0 auto;
	}

	.field {
		flex: 1;
		padding: 11px 13px;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: var(--text-body);
	}

	.field:focus {
		outline: none;
		border-color: var(--main-color);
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

	@media (max-width: 700px) {
		/* iOS Safari maps `bottom: 0` on a fixed element to the *large*
		   viewport, so the composer lands behind the browser toolbar. Pin the
		   height to the dynamic viewport and let the safe-area inset keep the
		   input clear of the home indicator. */
		.takeover {
			bottom: auto;
			height: 100dvh;
		}

		.header {
			padding: calc(16px + env(safe-area-inset-top, 0)) 16px 14px;
		}

		.pinned {
			margin-top: 10px;
			font-size: var(--text-title-md);
			line-height: 1.3;
		}

		.thread {
			padding: 18px 16px;
			gap: 18px;
		}

		.composer {
			padding: 12px 16px calc(16px + env(safe-area-inset-bottom, 0));
		}
	}
</style>
