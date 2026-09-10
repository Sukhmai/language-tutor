// Language code lists for the two per-text choices that are independent of
// the interface language (which is a Paraglide locale, see i18n.svelte.ts):
// the language of texts being studied ("input"), and the language
// translations are shown in ("target"). Both are picked on the submit form
// (see routes/submit/+page.svelte), not in Settings, and persisted in
// languageSettings.svelte.ts purely so the form can pre-fill next time.
//
// Input is pinned to Spanish today because the analyzer backend only loads
// spaCy's es_core_news_md model -- accepting other values would let users
// submit text the pipeline can't analyze. Target is English-only today
// because that's the only translation direction we've validated end to end.
// Both lists stay separate, narrow types rather than a shared `Language`
// union so widening one (e.g. adding an input language once the analyzer
// supports it) can't silently widen the other.

export const inputLanguages = ['es'] as const;
export type InputLanguage = (typeof inputLanguages)[number];
export const defaultInputLanguage: InputLanguage = 'es';

export const targetLanguages = ['en'] as const;
export type TargetLanguage = (typeof targetLanguages)[number];
export const defaultTargetLanguage: TargetLanguage = 'en';

export function isInputLanguage(value: unknown): value is InputLanguage {
	return (inputLanguages as readonly unknown[]).includes(value);
}

export function isTargetLanguage(value: unknown): value is TargetLanguage {
	return (targetLanguages as readonly unknown[]).includes(value);
}

// Options offered in the submit-form pickers. `available: false` entries
// render disabled ("coming soon") so the roadmap is visible without letting
// anyone submit a language the pipeline can't handle -- the `isInputLanguage`
// / `isTargetLanguage` guards above stay the real gate. Keep every
// `available: true` code present in the matching list above.
export type LanguageOption = { code: string; available: boolean };

export const inputLanguageOptions: readonly LanguageOption[] = [
	{ code: 'es', available: true },
	{ code: 'fr', available: false },
	{ code: 'de', available: false },
	{ code: 'it', available: false },
	{ code: 'pt', available: false }
];

export const targetLanguageOptions: readonly LanguageOption[] = [
	{ code: 'en', available: true },
	{ code: 'es', available: false },
	{ code: 'fr', available: false },
	{ code: 'de', available: false }
];

export function languageDisplayName(code: string, inLocale: string): string {
	return new Intl.DisplayNames([inLocale], { type: 'language' }).of(code) ?? code;
}
