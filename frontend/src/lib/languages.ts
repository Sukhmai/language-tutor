// Language code lists the analyzer supports: the language of texts being
// studied ("input") and the language translations are shown in ("target").
// Both are independent of the interface language (a Paraglide locale, see
// i18n.svelte.ts).
//
// These are not the set of courses currently offered. The backend's
// supported-course RPC is the source of truth for direction, and the active course (lib/course.ts) decides which pair a text
// is submitted under.
export const inputLanguages = ['es', 'en', 'fr', 'de', 'it'] as const;
export type InputLanguage = (typeof inputLanguages)[number];
export const defaultInputLanguage: InputLanguage = 'es';

export const targetLanguages = ['en', 'es', 'fr', 'de', 'it'] as const;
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
