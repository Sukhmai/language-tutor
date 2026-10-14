import { browser } from '$app/environment';

export type TranscriptMode = 'original' | 'native';

const STORAGE_KEY = 'transcript.mode';

// Which language the transcript reads in: the video's own ("original") or the
// learner's native one. A preference of the learner, not of a thread, so
// someone who reads in their own language stays there across videos.
// Starts as 'original' and reads storage in start() so the server render and
// first client render agree (see mobile.svelte.ts).
class TranscriptModeStore {
	current = $state<TranscriptMode>('original');

	start() {
		if (!browser) return;
		try {
			if (localStorage.getItem(STORAGE_KEY) === 'native') this.current = 'native';
		} catch {
			// storage unavailable: stay on the default
		}
	}

	set(mode: TranscriptMode) {
		this.current = mode;
		if (!browser) return;
		try {
			localStorage.setItem(STORAGE_KEY, mode);
		} catch {
			// the choice still holds for this session
		}
	}

	toggle() {
		this.set(this.current === 'native' ? 'original' : 'native');
	}
}

export const transcriptMode = new TranscriptModeStore();
