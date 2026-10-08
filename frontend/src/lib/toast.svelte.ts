// One-off confirmation pill ("Passkey created", "Signed out"). The root
// layout renders it; anything can raise it without a navigation.

class Toast {
	message = $state<string | null>(null);
	#timer: ReturnType<typeof setTimeout> | undefined;

	show(message: string, ms = 4500): void {
		clearTimeout(this.#timer);
		this.message = message;
		this.#timer = setTimeout(() => (this.message = null), ms);
	}
}

export const toast = new Toast();
