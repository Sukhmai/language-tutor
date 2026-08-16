import { browser } from '$app/environment';
import { themes, defaultThemeName, type ThemeName, type Theme } from './themes';

const STORAGE_KEY = 'theme';

function applyTheme(theme: Theme) {
	const root = document.documentElement.style;
	root.setProperty('--bg-color', theme.bg);
	root.setProperty('--main-color', theme.main);
	root.setProperty('--caret-color', theme.caret);
	root.setProperty('--sub-color', theme.sub);
	root.setProperty('--sub-alt-color', theme.subAlt);
	root.setProperty('--text-color', theme.text);
	root.setProperty('--error-color', theme.error);
	root.setProperty('--error-extra-color', theme.errorExtra);
	root.setProperty('--colorful-error-color', theme.colorfulError);
	root.setProperty('--colorful-error-extra-color', theme.colorfulErrorExtra);
	root.setProperty('--label-pos', theme.labelPos);
	root.setProperty('--label-tense', theme.labelTense);
	root.setProperty('--label-mood', theme.labelMood);
	root.setProperty('--label-person', theme.labelPerson);
	root.setProperty('--label-number', theme.labelNumber);
}

function loadStoredThemeName(): ThemeName {
	const stored = localStorage.getItem(STORAGE_KEY);
	return stored !== null && stored in themes ? (stored as ThemeName) : defaultThemeName;
}

class ThemeStore {
	current = $state<ThemeName>(defaultThemeName);

	constructor() {
		if (browser) {
			this.current = loadStoredThemeName();
			applyTheme(themes[this.current]);
		}
	}

	set(name: ThemeName) {
		this.current = name;
		if (browser) {
			localStorage.setItem(STORAGE_KEY, name);
			applyTheme(themes[name]);
		}
	}
}

export const themeStore = new ThemeStore();
