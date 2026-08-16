export function autogrow(node: HTMLTextAreaElement, value?: string) {
	const resize = () => {
		node.style.height = 'auto';
		node.style.height = `${node.scrollHeight}px`;
	};

	resize();
	node.addEventListener('input', resize);
	node.form?.addEventListener('reset', resize);

	return {
		update() {
			resize();
		},
		destroy() {
			node.removeEventListener('input', resize);
			node.form?.removeEventListener('reset', resize);
		}
	};
}
