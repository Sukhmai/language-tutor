import type { Thread } from '$lib/gen/thread/v1/thread_pb';
import { fallbackNativeLanguage, fallbackStudyLanguage } from '$lib/studyLanguage';
import { isInputLanguage } from '$lib/languages';
import { getCourseClient } from './courseClient';
import { getThreadClient } from './threadClient';

type LanguageThread = Pick<Thread, 'language' | 'isWelcome'> & { languagePending?: boolean };

/**
 * Languages the learner has texts in, most recently active first. Welcome
 * threads only count when nothing else exists, so the onboarding lesson
 * doesn't masquerade as a language the learner chose. Videos still awaiting
 * language detection carry only a guess, so they never define a language.
 */
export function learningLanguages(threads: LanguageThread[]): string[] {
	const own = threads.filter((t) => !t.isWelcome && !t.languagePending);
	const source = own.length ? own : threads.filter((t) => !t.languagePending);
	return [...new Set(source.map((t) => t.language))];
}

/**
 * The language being studied: the `?lang=` filter, else the most recent
 * text's language, plus every language the learner has texts in.
 */
export function deriveStudyLanguage(
	native: string,
	threads: LanguageThread[],
	requested?: string | null
): { studyLanguage: string; studyLanguages: string[] } {
	const langs = learningLanguages(threads);
	const studyLanguage =
		requested && isInputLanguage(requested) && (requested !== native || langs.includes(requested))
			? requested
			: (langs.find((l) => l !== native) ?? langs[0] ?? fallbackStudyLanguage);
	return { studyLanguage, studyLanguages: langs.length ? langs : [studyLanguage] };
}

async function loadNative(userId: string): Promise<string> {
	try {
		const { nativeLanguage } = await getCourseClient(userId).getNativeLanguage({});
		return nativeLanguage || fallbackNativeLanguage;
	} catch {
		return fallbackNativeLanguage;
	}
}

/** Native language + study languages for the root layout. */
export async function loadLanguageState(
	userId: string,
	threads: LanguageThread[],
	requested?: string | null
) {
	const native = await loadNative(userId);
	return { native, ...deriveStudyLanguage(native, threads, requested) };
}

/**
 * Just the study language, for loads/actions/endpoints that scope an RPC to
 * it. Reads the `?lang=` filter off `url` when given.
 */
export async function loadStudyLanguage(userId: string, url?: URL): Promise<string> {
	try {
		const [native, list] = await Promise.all([
			loadNative(userId),
			getThreadClient(userId).listThreads({ pageSize: 50 })
		]);
		return deriveStudyLanguage(native, list.threads, url?.searchParams.get('lang')).studyLanguage;
	} catch {
		return fallbackStudyLanguage;
	}
}
