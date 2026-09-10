import { describe, expect, it } from 'vitest';
import { hasProductionCorrection, productionFeedbackState } from './productionFeedback';

describe('productionFeedbackState', () => {
	it.each([
		[undefined, 'hidden'],
		[{ status: 'skipped' }, 'hidden'],
		[{ status: 'queued' }, 'pending'],
		[{ status: 'grading' }, 'pending'],
		[{ status: 'failed' }, 'failed'],
		[{ status: 'graded' }, 'graded']
	] as const)('maps %o to %s', (attempt, expected) => {
		expect(productionFeedbackState(attempt)).toBe(expected);
	});

	it('only exposes a correction on a graded result with correction text', () => {
		expect(hasProductionCorrection({ status: 'graded', correction: 'Había una vez.' })).toBe(true);
		expect(hasProductionCorrection({ status: 'graded', correction: '' })).toBe(false);
		expect(hasProductionCorrection({ status: 'failed', correction: 'stale' })).toBe(false);
	});
});
