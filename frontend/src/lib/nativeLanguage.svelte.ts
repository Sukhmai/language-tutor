import { browser } from '$app/environment';
import { invalidate } from '$app/navigation';
import { page } from '$app/state';
import { fallbackNativeLanguage } from './studyLanguage';
import { targetLanguages } from './languages';
import { getLocale, locales, setLocale, type Locale } from './paraglide/runtime.js';

// "I speak": the learner's native language. Glosses and native-language
// transcripts use it. The Go service owns it (users.native_language); the root
// layout loads it into page.data.nativeLanguage.
//
// The interface language can follow it ("Same as above", the default): when
// the native language has an interface locale the UI switches to it, otherwise
// English. Interface locales are listed in project.inlang/settings.json.

const FOLLOW_KEY = 'interface.followsNative';

export const nativeLanguageChoices = targetLanguages;

export function interfaceLocaleFor(native: string): Locale {
	return (locales as readonly string[]).includes(native) ? (native as Locale) : 'en';
}

class NativeLanguageStore {
	/** whether the interface language tracks "I speak" */
	follows = $state(false);

	get current(): string {
		return (page.data.nativeLanguage as string | undefined) ?? fallbackNativeLanguage;
	}

	// Read in start() (not the constructor) so the server render and first
	// client render agree. With nothing stored, "same as above" is on exactly
	// when it would change nothing.
	start() {
		if (!browser) return;
		let stored: string | null = null;
		try {
			stored = localStorage.getItem(FOLLOW_KEY);
		} catch {
			// private mode: fall through to the derived default
		}
		this.follows =
			stored === null ? getLocale() === interfaceLocaleFor(this.current) : stored === '1';
	}

	private persistFollow(value: boolean) {
		this.follows = value;
		try {
			localStorage.setItem(FOLLOW_KEY, value ? '1' : '0');
		} catch {
			// the choice still holds for this session
		}
	}

	/** Pick the interface language explicitly; stops it following "I speak". */
	chooseInterface(locale: Locale) {
		this.persistFollow(false);
		if (locale !== getLocale()) setLocale(locale);
	}

	followNative() {
		this.persistFollow(true);
		const locale = interfaceLocaleFor(this.current);
		if (locale !== getLocale()) setLocale(locale);
	}

	/** Returns false when the server refused the change. */
	async set(code: string): Promise<boolean> {
		if (code === this.current) return true;
		const response = await fetch('/api/native-language', {
			method: 'PUT',
			headers: { 'content-type': 'application/json' },
			body: JSON.stringify({ nativeLanguage: code })
		});
		if (!response.ok) return false;
		await Promise.all([invalidate('app:language'), invalidate('app:threads')]);
		if (this.follows) {
			const locale = interfaceLocaleFor(code);
			if (locale !== getLocale()) setLocale(locale);
		}
		return true;
	}
}

export const nativeLanguageStore = new NativeLanguageStore();
