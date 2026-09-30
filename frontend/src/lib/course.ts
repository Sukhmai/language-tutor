// The active course is a workspace-level concept: the rail lockup names it,
// and texts, vocab and practice are all scoped to it. The Go service owns
// the state (user_active_course); the root layout loads it once so every
// route reads it from page.data.course.

import { page } from '$app/state';

export interface Course {
	/** the language being learned (texts, lemmas, practice) */
	language: string;
	/** the language translations and glosses are shown in */
	targetLanguage: string;
}

export interface CourseState {
	courses: Course[];
	active: Course;
}

// The launched course. Used when the user service can't be reached so a
// mixed-version deploy keeps the existing product usable.
export const fallbackCourse: Course = { language: 'es', targetLanguage: 'en' };

export const fallbackCourseState: CourseState = {
	courses: [fallbackCourse],
	active: fallbackCourse
};

export function sameCourse(a: Course, b: Course): boolean {
	return a.language === b.language && a.targetLanguage === b.targetLanguage;
}

/** Stable key for keyed each blocks and analytics, e.g. "es-en". */
export function courseKey(course: Course): string {
	return `${course.language}-${course.targetLanguage}`;
}

/** The active course from the root layout's data (client/render only). */
export function activeCourse(): Course {
	return (page.data.course as CourseState | undefined)?.active ?? fallbackCourse;
}

/**
 * A new visitor's first-guess course from their resolved interface locale:
 * a Spanish-speaking browser is guessed to be learning English, everyone
 * else Spanish. Used once, at guest creation; the backend falls back to the
 * launched course if the guess isn't offered. After that the course and the
 * interface language are independent -- changing one never changes the other.
 */
export function inferCourseForLocale(locale: string): Course {
	return locale === 'es' ? { language: 'en', targetLanguage: 'es' } : fallbackCourse;
}
