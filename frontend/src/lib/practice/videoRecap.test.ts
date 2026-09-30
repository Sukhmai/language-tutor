import { describe, expect, it } from 'vitest';
import { passageSegments, tierDirection } from './videoRecap';

describe('passageSegments', () => {
	it('underlines whole words in order of appearance', () => {
		const segments = passageSegments('No hace falta amasar todavía; la harina se hidrate.', [
			{ surface: 'hidrate', tier: 'learning' },
			{ surface: 'amasar', tier: 'strong' }
		]);
		expect(segments).toEqual([
			{ text: 'No hace falta ' },
			{ text: 'amasar', tier: 'strong' },
			{ text: ' todavía; la harina se ' },
			{ text: 'hidrate', tier: 'learning' },
			{ text: '.' }
		]);
	});

	it('skips partial-word matches and repeated claims', () => {
		const segments = passageSegments('Tema, temas y el tema.', [
			{ surface: 'tema', tier: 'new' },
			{ surface: 'tema', tier: 'known' }
		]);
		expect(segments.filter((s) => s.tier)).toEqual([
			{ text: 'Tema', tier: 'new' },
			{ text: 'tema', tier: 'known' }
		]);
	});

	it('ignores surfaces that are missing', () => {
		expect(passageSegments('Hola.', [{ surface: 'adiós', tier: 'new' }])).toEqual([{ text: 'Hola.' }]);
	});
});

describe('tierDirection', () => {
	it('ranks tiers', () => {
		expect(tierDirection('new', 'learning')).toBe('up');
		expect(tierDirection('strong', 'familiar')).toBe('down');
		expect(tierDirection('familiar', 'familiar')).toBe('held');
	});
});
