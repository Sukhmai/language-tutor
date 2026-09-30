import { browser } from '$app/environment';

// Whether the practice runner plays its reward sounds. On by default; the
// toggle lives in the runner footer. Per device, like the other reader prefs.
const KEY = 'practice.sound';

export function readSoundPref(): boolean {
	if (!browser) return true;
	try {
		return localStorage.getItem(KEY) !== 'off';
	} catch {
		return true;
	}
}

export function writeSoundPref(on: boolean) {
	if (!browser) return;
	try {
		localStorage.setItem(KEY, on ? 'on' : 'off');
	} catch {
		// Private mode or storage disabled: the choice lasts this page only.
	}
}
