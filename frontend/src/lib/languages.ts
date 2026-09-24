// Language code lists for the two per-text choices that are independent of
// the interface language (which is a Paraglide locale, see i18n.svelte.ts):
// the language of texts being studied ("input"), and the language
// translations are shown in ("target"). Both are picked on the submit form
// (see routes/submit/+page.svelte), not in Settings, and persisted in
// languageSettings.svelte.ts purely so the form can pre-fill next time.
//
// These are analyzer-supported language codes, not the set of course pairs
// currently offered. The backend's supported-course RPC remains the source
// of truth for direction and rollout gating.
export const inputLanguages = ['es', 'en'] as const;
export type InputLanguage = (typeof inputLanguages)[number];
export const defaultInputLanguage: InputLanguage = 'es';

export const targetLanguages = ['en', 'es'] as const;
export type TargetLanguage = (typeof targetLanguages)[number];
export const defaultTargetLanguage: TargetLanguage = 'en';

export function isInputLanguage(value: unknown): value is InputLanguage {
	return (inputLanguages as readonly unknown[]).includes(value);
}

export function isTargetLanguage(value: unknown): value is TargetLanguage {
	return (targetLanguages as readonly unknown[]).includes(value);
}

export function languageDisplayName(code: string, inLocale: string): string {
	return new Intl.DisplayNames([inLocale], { type: 'language' }).of(code) ?? code;
}
