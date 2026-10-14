// Pure helpers for choosing the lesson and gloss language; kept free of
// $app imports so they are unit-testable (studyLanguage.ts reads page.data).

/** The lesson's language pair, as the welcome and user services take it. */
export interface WelcomeCourse {
	language: string;
	targetLanguage: string;
}

/**
 * Which language glosses are shown in for a text: whichever of the learner's
 * two languages the text is not in. A text in the learner's own language is
 * glossed in the language they are learning (welcome pick, else English).
 */
export function glossLanguageFor(textLanguage: string, native: string, learning = 'en'): string {
	return textLanguage === native ? learning : native;
}

/** Languages offered for both the native and the learning pick. */
export const welcomeLanguages = ['en', 'es', 'fr', 'de', 'it'] as const;
export type WelcomeLanguage = (typeof welcomeLanguages)[number];

export function isWelcomeLanguage(value: unknown): value is WelcomeLanguage {
	return (welcomeLanguages as readonly unknown[]).includes(value);
}

/** Cookies holding an anonymous visitor's welcome-picker choices. */
export const WELCOME_NATIVE_COOKIE = 'welcome_native';
export const WELCOME_LANGUAGE_COOKIE = 'welcome_language';

export interface WelcomeChoice {
	/** the visitor's native language, as they picked it */
	native: string;
	/** the language they are learning, as they picked it */
	learning: string;
	/** the lesson course: always the English video, glossed in `hover` */
	course: WelcomeCourse;
	/** the language whose glosses hover shows */
	hover: string;
	/** true until both languages have been picked */
	needsPick: boolean;
}

/**
 * What a visitor with no user sees. There is one English welcome video; the
 * visitor says which language they speak and which they are learning, and
 * nothing is inferred from the browser. A non-English speaker reads it with
 * glosses in their own language; an English speaker reads it with glosses in
 * the language they are learning. Until both are picked, English with Spanish
 * glosses sits behind the picker.
 */
export function welcomeChoice(nativePick?: string | null, learningPick?: string | null): WelcomeChoice {
	const picked = isWelcomeLanguage(nativePick) && isWelcomeLanguage(learningPick) && nativePick !== learningPick;
	const native = picked ? nativePick : 'en';
	const learning = picked ? learningPick : 'es';
	const hover = native === 'en' ? learning : native;
	return { native, learning, course: { language: 'en', targetLanguage: hover }, hover, needsPick: !picked };
}
