import { ReviewMode } from './gen/vocab/v1/vocab_pb';

export type MasteryEventKind = 'recognition' | 'typed_recognition' | 'recall' | 'production' | 'storm' | 'other';

// Prefer the stable skill identifier. Mode is a compatibility fallback for
// events returned by an older API that predates ReviewEvent.skill.
export function masteryEventKind(skill: string, source: string, mode: ReviewMode): MasteryEventKind {
	if (
		source === 'free_composition' ||
		(!source && (skill === 'free_composition' || mode === ReviewMode.PRODUCTION))
	) {
		return 'production';
	}
	// Word Storm writes its own evidence; name it so those rows are
	// identifiable in the history.
	if (source === 'storm') return 'storm';
	// A new source represents a new kind of learning event even if it happens
	// to update an existing skill. Show the generic label until that source has
	// an intentional localized name.
	if (source && source !== 'scheduled_review') return 'other';
	if (skill === 'meaning_recognition' || (!skill && mode === ReviewMode.RECOGNITION)) {
		return 'recognition';
	}
	if (skill === 'production' || (!skill && mode === ReviewMode.TYPED_RECOGNITION)) {
		return 'typed_recognition';
	}
	if (skill === 'cued_recall' || (!skill && mode === ReviewMode.RECALL)) {
		return 'recall';
	}
	return 'other';
}
