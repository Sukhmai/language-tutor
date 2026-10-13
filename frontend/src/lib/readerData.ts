import type { ListSetsResponse, SuggestExcerptsResponse } from '$lib/gen/practice/v1/practice_pb';
import type { Text } from '$lib/gen/text/v1/text_pb';
import type { Thread } from '$lib/gen/thread/v1/thread_pb';

/** What ThreadReader renders: one thread's source text and its study state. */
export type ReaderData = {
	thread: Thread;
	text: Text;
	savedSenses: Record<string, string>;
	excerpts: SuggestExcerptsResponse | null;
	excerptSets: ListSetsResponse | null;
};

/** The reader's one form-action result: a failed startVideoPractice. */
export type ReaderForm = { practiceError?: string; shareId?: string; shareError?: string; shareRevoked?: boolean; sharePreviewError?: string } | null | undefined;
