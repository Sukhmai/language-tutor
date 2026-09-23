// A stable color per passage, hashed from its textId -- every surface that
// shows a passage square (sidebar rows, hub passage rows, recap chain) uses
// this so the same passage always reads as the same color. Reuses existing
// theme label vars rather than adding new per-theme color tokens.
const PASSAGE_COLOR_VARS = ['--label-tense', '--label-pos', '--label-mood', '--label-person'];

export function passageColorVar(textId: string | undefined): string {
	if (!textId) return '--sub-color';
	let hash = 0;
	for (let i = 0; i < textId.length; i++) {
		hash = (hash * 31 + textId.charCodeAt(i)) >>> 0;
	}
	return PASSAGE_COLOR_VARS[hash % PASSAGE_COLOR_VARS.length];
}
