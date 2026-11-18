import { describe, expect, it } from 'vitest';
import { ReviewMode } from './gen/vocab/v1/vocab_pb';
import { masteryEventKind } from './masteryEvent';

describe('masteryEventKind', () => {
	it('labels current skills by their stable identifier', () => {
		expect(masteryEventKind('meaning_recognition', 'scheduled_review', ReviewMode.UNSPECIFIED)).toBe('recognition');
		expect(masteryEventKind('cued_recall', 'scheduled_review', ReviewMode.UNSPECIFIED)).toBe('recall');
		expect(masteryEventKind('production', 'scheduled_review', ReviewMode.UNSPECIFIED)).toBe('typed_recognition');
		expect(masteryEventKind('free_composition', 'free_composition', ReviewMode.UNSPECIFIED)).toBe('production');
	});

	it('names Word Storm evidence', () => {
		expect(masteryEventKind('meaning_recognition', 'storm', ReviewMode.UNSPECIFIED)).toBe('storm');
	});

	it('keeps an unknown future exercise visible under the generic label', () => {
		expect(masteryEventKind('future_listening_exercise', 'listening_challenge', ReviewMode.UNSPECIFIED)).toBe('other');
		expect(masteryEventKind('meaning_recognition', 'future_quiz', ReviewMode.RECOGNITION)).toBe('other');
	});

	it('supports responses from an older API without skill identifiers', () => {
		expect(masteryEventKind('', '', ReviewMode.PRODUCTION)).toBe('production');
	});
});
