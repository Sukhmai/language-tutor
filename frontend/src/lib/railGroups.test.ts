import { describe, expect, it } from 'vitest';
import { groupThreads, pendingThreads, WELCOME_GROUP } from './railGroups';

const t = (id: string, language: string, isWelcome = false, languagePending = false) => ({
	id,
	language,
	isWelcome,
	languagePending
});

describe('groupThreads', () => {
	it('orders groups by first appearance, i.e. most recent activity', () => {
		const groups = groupThreads([t('1', 'de'), t('2', 'es'), t('3', 'de'), t('4', 'fr')]);
		expect(groups.map((g) => g.key)).toEqual(['de', 'es', 'fr']);
		expect(groups[0].threads.map((x) => x.id)).toEqual(['1', '3']);
	});

	it('puts welcome lessons in a final group regardless of recency', () => {
		const groups = groupThreads([t('w', 'es', true), t('1', 'de'), t('2', 'es')]);
		expect(groups.map((g) => g.key)).toEqual(['de', 'es', WELCOME_GROUP]);
		expect(groups[2].language).toBeNull();
		expect(groups[1].threads.map((x) => x.id)).toEqual(['2']);
	});

	it('returns nothing for no threads', () => {
		expect(groupThreads([])).toEqual([]);
	});
});

describe('pending language', () => {
	it('keeps threads with an unsettled language out of every group', () => {
		const all = [t('p', 'es', false, true), t('1', 'es'), t('2', 'de')];
		expect(groupThreads(all).map((g) => g.key)).toEqual(['es', 'de']);
		expect(groupThreads(all)[0].threads.map((x) => x.id)).toEqual(['1']);
		expect(pendingThreads(all).map((x) => x.id)).toEqual(['p']);
	});

	it('drops a group whose only thread is pending', () => {
		expect(groupThreads([t('p', 'es', false, true)])).toEqual([]);
	});
});
