import { browser } from '$app/environment';
import { themes, defaultThemeName, type ThemeName } from './themes';

const STORAGE_KEY = 'theme';

// Colors themselves live in app.css as [data-theme='...'] blocks (with
// horizon as the bare :root default), not here, so that app.html's
// pre-hydration blocking script can select a theme by just setting this
// attribute — no CSS-var duplication needed in that inline script.
function applyTheme(name: ThemeName) {
	if (name === defaultThemeName) {
		document.documentElement.removeAttribute('data-theme');
	} else {
		document.documentElement.setAttribute('data-theme', name);
	}
}

function loadStoredThemeName(): ThemeName {
	const stored = localStorage.getItem(STORAGE_KEY);
	return stored !== null && stored in themes ? (stored as ThemeName) : defaultThemeName;
}

class ThemeStore {
	current = $state<ThemeName>(defaultThemeName);

	constructor() {
		if (browser) {
			// data-theme is already set by app.html's blocking head-script
			// (before this module even loads); this just syncs the store's
			// reactive state to match, no re-application needed.
			this.current = loadStoredThemeName();
		}
	}

	set(name: ThemeName) {
		this.current = name;
		if (browser) {
			localStorage.setItem(STORAGE_KEY, name);
			applyTheme(name);
		}
	}
}

export const themeStore = new ThemeStore();
