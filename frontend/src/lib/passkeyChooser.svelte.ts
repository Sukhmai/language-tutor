// Controller for the "Save progress" chooser. Every entry point (the nudge
// card, the pill, both settings footers) calls `passkeyChooser.show()`;
// SaveProgressChooser.svelte, mounted once in the root layout, renders it.

import { invalidateAll } from '$app/navigation';
import { m } from '$lib/paraglide/messages.js';
import { captureAnalytics } from '$lib/analytics';
import { toast } from '$lib/toast.svelte';
import {
	cancelPasskeyCeremony,
	classifyPasskeyError,
	createPasskey,
	passkeysSupported
} from '$lib/passkeyFlow';

export type ChooserState = 'idle' | 'waiting' | 'error' | 'unsupported';

class PasskeyChooser {
	open = $state(false);
	state = $state<ChooserState>('idle');
	#trigger: HTMLElement | null = null;

	/** Opens the chooser. Support is checked once, here, not per render. */
	async show(surface: string, trigger?: HTMLElement | null): Promise<void> {
		this.#trigger = trigger ?? (document.activeElement as HTMLElement | null);
		this.state = 'idle';
		this.open = true;
		captureAnalytics('save progress chooser opened', { surface });
		const supported = await passkeysSupported();
		if (this.open && !supported) this.state = 'unsupported';
	}

	/** Closes (aborting any browser prompt) and returns focus to the opener. */
	close(): void {
		if (!this.open) return;
		cancelPasskeyCeremony();
		this.open = false;
		this.state = 'idle';
		const trigger = this.#trigger;
		this.#trigger = null;
		queueMicrotask(() => trigger?.isConnected && trigger.focus());
	}

	async create(): Promise<void> {
		if (this.state === 'waiting' || this.state === 'unsupported') return;
		this.state = 'waiting';
		captureAnalytics('save progress method chosen', { method: 'passkey' });
		try {
			await createPasskey();
		} catch (error) {
			const failure = classifyPasskeyError(error);
			if (failure === 'aborted') return; // close() already reset the state
			captureAnalytics('passkey prompt failed', { stage: 'register', reason: failure });
			this.state = 'error';
			return;
		}
		this.close();
		toast.show(m.acctPromptConfirmPasskey());
		// The server flipped the session to hasAccount; reload layout data so
		// the footer shows "Sign out" and the nudge retires.
		await invalidateAll();
	}

	/** Google is a normal navigation; this only records the choice. */
	chooseGoogle(): void {
		captureAnalytics('save progress method chosen', { method: 'google' });
	}
}

export const passkeyChooser = new PasskeyChooser();
