import type { ProductionAttempt } from '$lib/gen/vocab/v1/vocab_pb';

export type ProductionFeedbackState = 'hidden' | 'pending' | 'failed' | 'graded';

export function productionFeedbackState(
	attempt: Pick<ProductionAttempt, 'status'> | undefined
): ProductionFeedbackState {
	if (!attempt || attempt.status === 'skipped') return 'hidden';
	if (attempt.status === 'graded') return 'graded';
	if (attempt.status === 'failed') return 'failed';
	return 'pending';
}

export function hasProductionCorrection(
	attempt: Pick<ProductionAttempt, 'status' | 'correction'> | undefined
): boolean {
	return attempt?.status === 'graded' && attempt.correction !== '';
}
