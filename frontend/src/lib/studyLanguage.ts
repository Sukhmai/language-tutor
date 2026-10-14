// A learner has one native ("I speak") language, and each text carries the
// language it was detected in. The language currently being studied is derived
// from that (the `?lang=` filter, else the most recent text's language); the
// root layout computes it once, so every route reads it from page data.

import { page } from '$app/state';

/** Used when the user service can't be reached, so a mixed-version deploy keeps the product usable. */
export const fallbackStudyLanguage = 'es';
export const fallbackNativeLanguage = 'en';

/** The learner's native ("I speak") language (client/render only). */
export function nativeLanguage(): string {
	return (page.data.nativeLanguage as string | undefined) ?? fallbackNativeLanguage;
}

/** The language being studied, from the root layout's data (client/render only). */
export function studyLanguage(): string {
	return (page.data.studyLanguage as string | undefined) ?? fallbackStudyLanguage;
}
