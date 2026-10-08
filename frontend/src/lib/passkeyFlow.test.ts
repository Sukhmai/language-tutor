import { describe, expect, it } from 'vitest';
import { classifyPasskeyError } from './passkeyFlow';

describe('classifyPasskeyError', () => {
	it('treats a closed prompt as dismissed', () => {
		expect(classifyPasskeyError({ name: 'NotAllowedError' })).toBe('dismissed');
		expect(classifyPasskeyError({ name: 'AbortError' })).toBe('dismissed');
	});

	it('treats our own cancellation as aborted, even though the DOM error is AbortError', () => {
		expect(classifyPasskeyError({ name: 'AbortError', code: 'ERROR_CEREMONY_ABORTED' })).toBe('aborted');
	});

	it('treats everything else as failed', () => {
		expect(classifyPasskeyError({ name: 'InvalidStateError' })).toBe('failed');
		expect(classifyPasskeyError(new Error('boom'))).toBe('failed');
		expect(classifyPasskeyError(null)).toBe('failed');
	});
});
