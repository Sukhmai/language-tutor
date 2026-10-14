// The left rail groups texts by the language they were detected in. Threads
// arrive most-recently-active first, so a group's position is where its first
// thread appears. Onboarding lessons form a final "Getting started" group.

export const WELCOME_GROUP = 'welcome';

export interface RailGroup<T> {
	/** the language code, or WELCOME_GROUP */
	key: string;
	/** null for the welcome group */
	language: string | null;
	threads: T[];
}

// A video whose language the worker hasn't settled yet only carries the
// language it was submitted under, which is a guess. It stays out of the
// language groups and is listed on its own until detection re-homes it.
interface Groupable {
	language: string;
	isWelcome: boolean;
	languagePending?: boolean;
}

export function pendingThreads<T extends Groupable>(threads: T[]): T[] {
	return threads.filter((t) => t.languagePending);
}

export function groupThreads<T extends Groupable>(threads: T[]): RailGroup<T>[] {
	const byKey = new Map<string, RailGroup<T>>();
	for (const t of threads) {
		if (t.languagePending) continue;
		const key = t.isWelcome ? WELCOME_GROUP : t.language;
		let group = byKey.get(key);
		if (!group) {
			group = { key, language: t.isWelcome ? null : t.language, threads: [] };
			byKey.set(key, group);
		}
		group.threads.push(t);
	}
	const welcome = byKey.get(WELCOME_GROUP);
	byKey.delete(WELCOME_GROUP);
	return welcome ? [...byKey.values(), welcome] : [...byKey.values()];
}
