import { browser } from '$app/environment';
import { env } from '$env/dynamic/public';
import posthog from 'posthog-js';

export type AnalyticsEvent =
	| 'learning time recorded'
	| 'video playback started'
	| 'video watch milestone reached'
	| 'video watch time recorded'
	| 'video transcript seeked'
	| 'video language prompted'
	| 'video language confirmation failed'
	| 'selection copied'
	| 'practice session completed'
	| 'practice grade mismatch'
	| 'pronunciation attempt failed'
	| 'settings opened'
	| 'setting changed'
	| 'feedback link clicked'
	| 'account prompt shown'
	| 'account prompt dismissed'
	| 'account prompt accepted'
	| 'anki transfer opened'
	| 'practice excerpt replayed'
	| 'practice excerpt played'
	| 'practice excerpt offered'
	| 'save progress chooser opened'
	| 'save progress method chosen'
	| 'passkey prompt failed'
	| 'sign in methods changed';

type Properties = Record<string, string | number | boolean | null | undefined>;

let initialized = false;
let lastPageview = '';
let activeSeconds = 0;
let lastTick = 0;
let lastInteraction = 0;
let activeTimer: number | undefined;
let activeRoute = '';

export function normalizeRoute(pathname: string): string {
	if (/^\/thread\/[^/]+/.test(pathname)) return '/thread/:id';
	if (/^\/share\/[^/]+/.test(pathname)) return '/share/:id';
	if (/^\/vocab\/[^/]+/.test(pathname)) return '/vocab/:id';
	return pathname;
}

export function initializeAnalytics(userId: string | null, hasAccount: boolean, interfaceLanguage: string) {
	if (!browser || initialized || !env.PUBLIC_POSTHOG_PROJECT_TOKEN) return;
	posthog.init(env.PUBLIC_POSTHOG_PROJECT_TOKEN, {
		api_host: env.PUBLIC_POSTHOG_HOST || 'https://us.i.posthog.com',
		defaults: '2026-05-30',
		autocapture: false,
		capture_pageview: false,
		capture_pageleave: true,
		person_profiles: 'identified_only',
		session_recording: {
			maskAllInputs: true,
			maskTextSelector: '*',
			maskCapturedNetworkRequestFn: (request) => {
				if (request.name) request.name = request.name.split('?')[0] ?? request.name;
				return request;
			}
		}
	});
	// An anonymous visitor (no user until they act) is tracked without a
	// person profile; identifyAnalyticsUser attaches the id once one exists.
	if (userId) {
		posthog.identify(userId, {
			has_account: hasAccount,
			interface_language: interfaceLanguage
		});
	}
	initialized = true;
	activeRoute = normalizeRoute(window.location.pathname);
	startActiveTime();
}

/** Attaches a user to the running session, e.g. once an anonymous visitor acts. */
export function identifyAnalyticsUser(userId: string, hasAccount: boolean, interfaceLanguage: string) {
	if (!initialized) return;
	posthog.identify(userId, { has_account: hasAccount, interface_language: interfaceLanguage });
}

export function capturePageview(url: URL) {
	if (!initialized) return;
	const pageKey = `${url.pathname}${url.search}`;
	if (pageKey === lastPageview) return;
	flushActiveTime();
	lastPageview = pageKey;
	activeRoute = normalizeRoute(url.pathname);
	posthog.capture('$pageview', {
		$current_url: `${url.origin}${activeRoute}`,
		route: activeRoute
	});
}

export function captureAnalytics(event: AnalyticsEvent, properties: Properties = {}) {
	if (!initialized) return false;
	posthog.capture(event, properties);
	return true;
}

function startActiveTime() {
	lastTick = Date.now();
	lastInteraction = lastTick;
	const noteInteraction = () => (lastInteraction = Date.now());
	for (const event of ['pointerdown', 'keydown', 'scroll', 'touchstart'] as const) {
		window.addEventListener(event, noteInteraction, { passive: true });
	}
	window.addEventListener('visibilitychange', () => {
		if (document.visibilityState === 'hidden') flushActiveTime();
		else lastTick = Date.now();
	});
	window.addEventListener('pagehide', flushActiveTime);
	activeTimer = window.setInterval(() => {
		const now = Date.now();
		if (document.visibilityState === 'visible' && now - lastInteraction <= 60_000) {
			activeSeconds += Math.min(5, Math.max(0, (now - lastTick) / 1000));
		}
		lastTick = now;
		if (activeSeconds >= 60) flushActiveTime();
	}, 5_000);
}

export function flushActiveTime() {
	if (!initialized || activeSeconds < 5) return;
	posthog.capture('learning time recorded', {
		active_seconds: Math.round(activeSeconds),
		route: activeRoute || normalizeRoute(window.location.pathname)
	});
	activeSeconds = 0;
	lastTick = Date.now();
}

export function stopAnalyticsForTest() {
	if (activeTimer !== undefined) window.clearInterval(activeTimer);
	activeTimer = undefined;
}
