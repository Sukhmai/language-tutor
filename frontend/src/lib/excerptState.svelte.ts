import type { ExcerptEntry } from '$lib/practice/excerpts';

// The thread page's video excerpts, shared with the study panel card and
// the mobile study sheet, which the root layout mounts outside the page.
// Mirrors studyReport: the page publishes, the panel reads, and the page
// clears on destroy.
class ExcerptPanel {
	threadId = $state('');
	textId = $state('');
	entries = $state<ExcerptEntry[]>([]);
	// tokenStart of the card's selected row (defaults to the next excerpt).
	selected = $state<number | null>(null);
	// tokenStart of the card row under the pointer; the transcript tints it.
	hovered = $state<number | null>(null);

	get visible(): boolean {
		return this.threadId !== '' && this.entries.length > 0;
	}

	get selectedEntry(): ExcerptEntry | undefined {
		return (
			this.entries.find((e) => e.tokenStart === this.selected) ??
			this.entries.find((e) => e.state === 'next') ??
			this.entries[0]
		);
	}

	publish(p: { threadId: string; textId: string; entries: ExcerptEntry[] }) {
		if (p.threadId !== this.threadId) {
			this.selected = null;
			this.hovered = null;
		}
		this.threadId = p.threadId;
		this.textId = p.textId;
		this.entries = p.entries;
	}

	clear(threadId: string) {
		if (this.threadId !== threadId) return;
		this.threadId = '';
		this.textId = '';
		this.entries = [];
		this.selected = null;
		this.hovered = null;
	}
}

export const excerptPanel = new ExcerptPanel();

// Scrolls the transcript to an excerpt's bracket.
export function scrollToExcerpt(tokenStart: number) {
	document
		.querySelector(`[data-excerpt-start="${tokenStart}"]`)
		?.scrollIntoView({ behavior: 'smooth', block: 'center' });
}
