import { describe, expect, it } from 'vitest';
import { glossLanguageFor, welcomeChoice } from './welcomeChoice';

describe('welcomeChoice', () => {
	it('asks for both languages until they have been picked', () => {
		expect(welcomeChoice().needsPick).toBe(true);
		expect(welcomeChoice('de').needsPick).toBe(true);
		expect(welcomeChoice(undefined, 'de').needsPick).toBe(true);
		expect(welcomeChoice('junk', 'de').needsPick).toBe(true);
	});

	it('rejects the same language for both', () => {
		expect(welcomeChoice('de', 'de').needsPick).toBe(true);
	});

	it('glosses in the learning language for an English speaker', () => {
		const c = welcomeChoice('en', 'de');
		expect(c).toMatchObject({ native: 'en', learning: 'de', hover: 'de', needsPick: false });
		expect(c.course).toEqual({ language: 'en', targetLanguage: 'de' });
	});

	it('glosses in their own language for anyone else', () => {
		const c = welcomeChoice('es', 'en');
		expect(c).toMatchObject({ native: 'es', learning: 'en', hover: 'es', needsPick: false });
		expect(c.course).toEqual({ language: 'en', targetLanguage: 'es' });
		expect(welcomeChoice('it', 'fr').course.targetLanguage).toBe('it');
	});

	it('shows English with Spanish glosses behind the picker', () => {
		expect(welcomeChoice().course).toEqual({ language: 'en', targetLanguage: 'es' });
	});
});

describe('glossLanguageFor', () => {
	it('glosses in the native language for a foreign-language text', () => {
		expect(glossLanguageFor('de', 'en')).toBe('en');
	});

	it("glosses in the learning language for a text in the learner's own language", () => {
		expect(glossLanguageFor('en', 'en', 'de')).toBe('de');
	});
});
