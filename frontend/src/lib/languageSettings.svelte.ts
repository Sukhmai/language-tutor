import { browser } from '$app/environment';
import {
	inputLanguages,
	targetLanguages,
	defaultInputLanguage,
	defaultTargetLanguage,
	isInputLanguage,
	isTargetLanguage,
	type InputLanguage,
	type TargetLanguage
} from './languages';

const INPUT_STORAGE_KEY = 'input-language';
const TARGET_STORAGE_KEY = 'target-language';

class InputLanguageStore {
	current = $state<InputLanguage>(defaultInputLanguage);

	constructor() {
		if (browser) {
			const stored = localStorage.getItem(INPUT_STORAGE_KEY);
			this.current = isInputLanguage(stored) ? stored : defaultInputLanguage;
		}
	}

	set(language: InputLanguage) {
		this.current = language;
		if (browser) localStorage.setItem(INPUT_STORAGE_KEY, language);
	}
}

class TargetLanguageStore {
	current = $state<TargetLanguage>(defaultTargetLanguage);

	constructor() {
		if (browser) {
			const stored = localStorage.getItem(TARGET_STORAGE_KEY);
			this.current = isTargetLanguage(stored) ? stored : defaultTargetLanguage;
		}
	}

	set(language: TargetLanguage) {
		this.current = language;
		if (browser) localStorage.setItem(TARGET_STORAGE_KEY, language);
	}
}

export const inputLanguageStore = new InputLanguageStore();
export const targetLanguageStore = new TargetLanguageStore();

// re-exported for convenience so components only need one import
export { inputLanguages, targetLanguages };
