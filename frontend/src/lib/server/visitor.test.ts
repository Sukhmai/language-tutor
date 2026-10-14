import { describe, expect, it } from 'vitest';
import { classifyCookieless, type CookielessAction } from './visitor';

function classify(method: string, path: string): CookielessAction {
	return classifyCookieless({
		request: new Request(`https://amari.study${path}`, { method }),
		url: new URL(`https://amari.study${path}`)
	});
}

// What creates a user is the thing that matters here: every `guest` row is a
// real user in the database, and crawlers must never produce one.
describe('classifyCookieless', () => {
	it('serves the welcome reader and its read-only media without a user', () => {
		expect(classify('GET', '/')).toBe('anonymous');
		expect(classify('HEAD', '/')).toBe('anonymous');
		expect(classify('GET', '/sitemap.xml')).toBe('anonymous');
		expect(classify('GET', '/api/text/abc/audio')).toBe('anonymous');
		expect(classify('GET', '/api/text/abc/timing')).toBe('anonymous');
	});

	it('lets sign-in and the explicit session start run without a user', () => {
		expect(classify('GET', '/auth/google')).toBe('anonymous');
		expect(classify('GET', '/auth/google/callback')).toBe('anonymous');
		// Passkey sign-in is public and must not mint a guest as a side effect;
		// enrollment (a signed-in action) is a normal write and does.
		expect(classify('GET', '/auth')).toBe('anonymous');
		expect(classify('POST', '/auth/passkey/login/options')).toBe('anonymous');
		expect(classify('POST', '/auth/passkey/login/verify')).toBe('anonymous');
		expect(classify('POST', '/api/passkey/register/options')).toBe('guest');
		expect(classify('POST', '/api/session/start')).toBe('anonymous');
	});

	it('creates a guest when a visitor acts', () => {
		expect(classify('POST', '/?/saveWord')).toBe('guest');
		expect(classify('POST', '/api/text/abc/ask')).toBe('guest');
		expect(classify('GET', '/submit')).toBe('guest');
		expect(classify('GET', '/practice/video/123')).toBe('guest');
		expect(classify('GET', '/vocab')).toBe('guest');
		expect(classify('GET', '/assessment')).toBe('guest');
		expect(classify('PUT', '/api/native-language')).toBe('guest');
	});

	it('never creates a user just to look at something that is not theirs', () => {
		expect(classify('GET', '/thread/f4031ffd-9ca0-4817-972f-39371a969c0b')).toBe('redirect');
		expect(classify('GET', '/api/native-language')).toBe('redirect');
		expect(classify('GET', '/api/text/abc/inspect')).toBe('redirect');
		expect(classify('GET', '/wp-login.php')).toBe('redirect');
		expect(classify('GET', '/.env')).toBe('redirect');
	});

	it('does not treat a path that merely starts like a user page as one', () => {
		expect(classify('GET', '/submitted')).toBe('redirect');
		expect(classify('GET', '/practiceXYZ')).toBe('redirect');
	});
});
