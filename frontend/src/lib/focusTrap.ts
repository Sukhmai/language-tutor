// Svelte action: modal focus behaviour for dialogs. Moves focus inside on
// mount, keeps Tab/Shift+Tab cycling within the node, and calls onEscape.
// Returning focus to the trigger is the opener's job (it knows the trigger).

const FOCUSABLE =
	'a[href], button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex="-1"])';

function focusables(node: HTMLElement): HTMLElement[] {
	return [...node.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(
		(el) => el.getAttribute('aria-disabled') !== 'true' && el.offsetParent !== null
	);
}

export function focusTrap(node: HTMLElement, options: { onEscape?: () => void } = {}) {
	let current = options;

	function onKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.stopPropagation();
			current.onEscape?.();
			return;
		}
		if (event.key !== 'Tab') return;
		const items = focusables(node);
		if (items.length === 0) {
			event.preventDefault();
			node.focus();
			return;
		}
		const first = items[0];
		const last = items[items.length - 1];
		const active = document.activeElement;
		if (event.shiftKey && (active === first || !node.contains(active))) {
			event.preventDefault();
			last.focus();
		} else if (!event.shiftKey && (active === last || !node.contains(active))) {
			event.preventDefault();
			first.focus();
		}
	}

	node.addEventListener('keydown', onKeydown);
	// Wait a frame so a sheet that animates in has become visible/focusable.
	const raf = requestAnimationFrame(() => (focusables(node)[0] ?? node).focus());

	return {
		update(next: { onEscape?: () => void }) {
			current = next;
		},
		destroy() {
			cancelAnimationFrame(raf);
			node.removeEventListener('keydown', onKeydown);
		}
	};
}
