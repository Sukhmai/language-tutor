import { browser } from '$app/environment';
import { WELCOME_GROUP } from './railGroups';

const STORAGE_KEY = 'rail.collapsed';

// Remembers which rail groups the learner collapsed, per language. Only
// explicit choices are stored; "Getting started" defaults to collapsed. Storage
// is read in start() rather than the constructor so server and first client
// render agree (see mobile.svelte.ts).
class RailCollapse {
	private choices = $state<Record<string, boolean>>({});

	start() {
		if (!browser) return;
		try {
			const raw = localStorage.getItem(STORAGE_KEY);
			const parsed: unknown = raw ? JSON.parse(raw) : {};
			if (parsed && typeof parsed === 'object') {
				this.choices = Object.fromEntries(
					Object.entries(parsed).filter(([, v]) => typeof v === 'boolean')
				);
			}
		} catch {
			// unreadable storage: fall back to defaults
		}
	}

	isCollapsed(key: string): boolean {
		return this.choices[key] ?? key === WELCOME_GROUP;
	}

	toggle(key: string) {
		this.choices = { ...this.choices, [key]: !this.isCollapsed(key) };
		if (!browser) return;
		try {
			localStorage.setItem(STORAGE_KEY, JSON.stringify(this.choices));
		} catch {
			// private mode etc.: the choice still holds for this session
		}
	}
}

export const railCollapse = new RailCollapse();
