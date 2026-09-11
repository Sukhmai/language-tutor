import { describe, expect, it, vi } from 'vitest';
import { writeTextToClipboard } from './selectionClipboard';

function copyEvent(hasClipboard = true) {
	const setData = vi.fn();
	const preventDefault = vi.fn();
	return {
		event: {
			clipboardData: hasClipboard ? { setData } : null,
			preventDefault
		} as unknown as Pick<ClipboardEvent, 'clipboardData' | 'preventDefault'>,
		setData,
		preventDefault
	};
}

describe('writeTextToClipboard', () => {
	it('writes plain text and cancels native copy', () => {
		const { event, setData, preventDefault } = copyEvent();

		expect(writeTextToClipboard(event, 'Hola, mundo')).toBe(true);
		expect(setData).toHaveBeenCalledWith('text/plain', 'Hola, mundo');
		expect(preventDefault).toHaveBeenCalledOnce();
	});

	it('leaves native copy behavior alone for empty text', () => {
		const { event, setData, preventDefault } = copyEvent();

		expect(writeTextToClipboard(event, '')).toBe(false);
		expect(setData).not.toHaveBeenCalled();
		expect(preventDefault).not.toHaveBeenCalled();
	});

	it('does not cancel copy when clipboard data is unavailable', () => {
		const { event, preventDefault } = copyEvent(false);

		expect(writeTextToClipboard(event, 'Hola, mundo')).toBe(false);
		expect(preventDefault).not.toHaveBeenCalled();
	});
});
