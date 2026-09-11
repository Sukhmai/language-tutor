/**
 * Put text on the synchronous `copy` event clipboard. Returns whether the
 * event was handled so callers can record the outcome. Unlike the async
 * Clipboard API, this needs no separate permission prompt and covers keyboard
 * shortcuts as well as the browser's Copy command.
 */
export function writeTextToClipboard(
	event: Pick<ClipboardEvent, 'clipboardData' | 'preventDefault'>,
	text: string
): boolean {
	if (!text || !event.clipboardData) return false;
	event.clipboardData.setData('text/plain', text);
	event.preventDefault();
	return true;
}
