import { untrack } from 'svelte';
import {
	createTextContext,
	setTextContext,
	syncSavedSenses,
	type TextContext,
	type TextContextData
} from '$lib/textContext';

/**
 * The one call a route makes to make TargetText work in its subtree. Call it
 * during component init with the server's `loadTextContext` result.
 *
 * Owns the page's single live saved-word map (seeded from the server, brought
 * back in line whenever the load re-runs) and publishes the context. A null
 * `data` still provides a context, whose slices are empty, so TargetText falls
 * back to plain text rather than failing.
 */
export function provideTextContext(
	data: () => TextContextData | null | undefined,
	textId: () => string
): TextContext {
	const savedSenses = $state<Record<string, string>>(untrack(() => ({ ...data()?.savedSenses })));
	$effect(() => {
		const fresh = data()?.savedSenses;
		if (fresh) syncSavedSenses(savedSenses, fresh);
	});
	const context = createTextContext(() => data() ?? { textId: textId(), content: '', tokens: [] }, savedSenses);
	setTextContext(context);
	return context;
}
