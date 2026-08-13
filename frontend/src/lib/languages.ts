// Language code lists for the two settings that are independent of the
// interface language (which is a Paraglide locale, see i18n.svelte.ts /
// SettingsMenu.svelte): the language of texts being studied ("input"), and
// the language translations are shown in ("target").
//
// Input is pinned to Spanish today because the analyzer backend only loads
// spaCy's es_core_news_md model -- offering other values here would let
// users submit text the pipeline can't actually analyze. Target has no such
// constraint (the LLM translator accepts any language), so both interface
// languages are offered. Both lists stay separate, narrow types rather than
// a shared `Language` union so widening one (e.g. adding an input language
// once the analyzer supports it) can't silently widen the other.

export const inputLanguages = ['es'] as const;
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
