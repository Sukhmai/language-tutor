// Lifecycle for the "sign in with Google to save your progress" nudge.
//
// Every visitor already has a real (guest) account server-side -- all their
// texts, saved words and mastery are persisted against it. What's fragile is
// the binding between this browser and that guest user: a 7-day sliding
// session cookie. Clear it, idle past 7 days, or open another browser/device
// and hooks.server.ts mints a fresh guest and the old progress is orphaned.
// Signing in with Google welds a durable credential onto the current guest
// user in place (no data lost) and unlocks cross-device access.
//
// This module owns *when* to surface that nudge: value-gated so it never
// fires before there's progress worth keeping, and self-quieting so it stops
// asking after a few dismissals. Shape mirrors theme.svelte.ts -- a single
// $state singleton, all storage access behind `browser` + try/catch because
// the instance is shared across concurrent SSR requests.

import { browser } from '$app/environment';

const STORAGE_KEY = 'acctPrompt.v1';

// After a "Not now", stay quiet for three days.
const DISMISS_BACKOFF_MS = 72 * 60 * 60 * 1000;
// A gap this long since the last visit reads as "came back", not "still here".
const RETURN_VISIT_GAP_MS = 24 * 60 * 60 * 1000;
// Stop showing the active nudge entirely after this many dismissals; the
// passive "Save progress" affordance stays.
const MAX_DISMISSALS = 3;
// Closing the passive pill hides it for this long.
const PILL_DISMISS_BACKOFF_MS = 72 * 60 * 60 * 1000;

// Ambient triggers are hidden on these routes so the nudge never lands
// mid-task. Explicit completion triggers (practice/probe finished) ignore
// this list -- finishing a session is exactly the right moment to ask.
const SUPPRESSED_PATHS = ['/auth', '/practice/session', '/assessment'];

export type PromptReason = 'returning' | 'investment' | 'practice_complete' | 'probe_complete';

type CompletionTrigger = 'practice_complete' | 'probe_complete';

export type PromptContext = {
	hasAccount: boolean;
	pathname: string;
	threadCount: number;
	dueCount: number;
	/** Set by a route that just finished a session; bypasses path suppression. */
	trigger?: CompletionTrigger;
};

type Persisted = {
	dismissCount: number;
	/** epoch ms of the last "Not now"; 0 = never dismissed. */
	dismissedAt: number;
	/** epoch ms of the last recorded visit; 0 = first ever. */
	lastSeen: number;
	/** epoch ms of the last "x" on the passive pill; 0 = never closed. */
	pillDismissedAt: number;
};

const EMPTY: Persisted = { dismissCount: 0, dismissedAt: 0, lastSeen: 0, pillDismissedAt: 0 };

function read(): Persisted {
	if (!browser) return { ...EMPTY };
	try {
		const raw = localStorage.getItem(STORAGE_KEY);
		if (!raw) return { ...EMPTY };
		const parsed = JSON.parse(raw) as Partial<Persisted>;
		return {
			dismissCount: Number(parsed.dismissCount) || 0,
			dismissedAt: Number(parsed.dismissedAt) || 0,
			lastSeen: Number(parsed.lastSeen) || 0,
			pillDismissedAt: Number(parsed.pillDismissedAt) || 0
		};
	} catch {
		return { ...EMPTY };
	}
}

function write(value: Persisted): void {
	if (!browser) return;
	try {
		localStorage.setItem(STORAGE_KEY, JSON.stringify(value));
	} catch {
		// Private mode / disabled storage: the nudge just won't remember.
	}
}

function isSuppressedPath(pathname: string): boolean {
	return SUPPRESSED_PATHS.some((p) => pathname === p || pathname.startsWith(`${p}/`));
}

class AcctPrompt {
	/** Whether the active nudge (card / mobile sheet) is on screen. */
	visible = $state(false);
	reason = $state<PromptReason>('investment');
	/** Bumped when the pill is closed so derived visibility re-reads storage. */
	pillTick = $state(0);
	/** At most one active nudge per tab load, regardless of navigation. */
	#shownThisTab = false;

	/**
	 * Record that the app was opened and report whether this looks like a
	 * return visit (evaluated against the *previous* lastSeen). Call once per
	 * layout mount.
	 */
	touch(): boolean {
		const prev = read();
		const now = Date.now();
		const isReturnVisit = prev.lastSeen > 0 && now - prev.lastSeen > RETURN_VISIT_GAP_MS;
		write({ ...prev, lastSeen: now });
		return isReturnVisit;
	}

	/**
	 * Whether the quiet "Save progress" pill should render: a guest, off the
	 * suppressed routes, who has already dismissed the active nudge at least
	 * once (before that, the nudge itself is the affordance) and hasn't closed
	 * the pill itself within the backoff window.
	 */
	passiveVisible(ctx: Pick<PromptContext, 'hasAccount' | 'pathname'>): boolean {
		if (!browser || ctx.hasAccount || isSuppressedPath(ctx.pathname)) return false;
		const state = read();
		if (state.dismissCount < 1) return false;
		return Date.now() - state.pillDismissedAt >= PILL_DISMISS_BACKOFF_MS;
	}

	/**
	 * Evaluate the triggers and, if one fires and nothing is holding it back,
	 * show the nudge. Safe to call on every navigation.
	 */
	maybeShow(ctx: PromptContext, opts: { isReturnVisit?: boolean } = {}): void {
		if (!browser || ctx.hasAccount || this.#shownThisTab) return;
		if (!ctx.trigger && isSuppressedPath(ctx.pathname)) return;

		const state = read();
		if (state.dismissCount >= MAX_DISMISSALS) return;
		if (state.dismissedAt > 0 && Date.now() - state.dismissedAt < DISMISS_BACKOFF_MS) return;

		let reason: PromptReason | undefined;
		if (ctx.trigger) {
			reason = ctx.trigger;
		} else if (opts.isReturnVisit && ctx.threadCount >= 1) {
			reason = 'returning';
		} else if (ctx.threadCount >= 2 || ctx.dueCount >= 1) {
			reason = 'investment';
		}
		if (!reason) return;

		this.reason = reason;
		this.visible = true;
		this.#shownThisTab = true;
	}

	/** "Not now": hide and back off, counting toward the quiet-forever cap. */
	dismiss(): void {
		this.visible = false;
		const state = read();
		write({ ...state, dismissCount: state.dismissCount + 1, dismissedAt: Date.now() });
	}

	/** The pill's "x": hide it for the backoff window. */
	dismissPill(): void {
		write({ ...read(), pillDismissedAt: Date.now() });
		this.pillTick += 1;
	}

	/** Hide without penalty (the user is on their way to sign in). */
	accept(): void {
		this.visible = false;
	}
}

export const acctPrompt = new AcctPrompt();
