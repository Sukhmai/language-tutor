import { describe, expect, it } from 'vitest';
import { canRemove, needsSecondPasskey, type PasskeyMethod } from './signInMethods';

const pk = (id: string): PasskeyMethod => ({ id, name: 'Passkey', createdAt: '2026-10-07T00:00:00Z', lastUsedAt: null });

describe('sign-in method rules', () => {
	it('hides Remove on the only method', () => {
		expect(canRemove({ googleLinked: false, passkeys: [pk('a')] })).toBe(false);
		expect(canRemove({ googleLinked: true, passkeys: [] })).toBe(false);
	});

	it('allows Remove once there is another method', () => {
		expect(canRemove({ googleLinked: false, passkeys: [pk('a'), pk('b')] })).toBe(true);
		expect(canRemove({ googleLinked: true, passkeys: [pk('a')] })).toBe(true);
	});

	it('nudges a second passkey only for a lone passkey without Google', () => {
		expect(needsSecondPasskey({ googleLinked: false, passkeys: [pk('a')] })).toBe(true);
		expect(needsSecondPasskey({ googleLinked: true, passkeys: [pk('a')] })).toBe(false);
		expect(needsSecondPasskey({ googleLinked: false, passkeys: [pk('a'), pk('b')] })).toBe(false);
	});
});
