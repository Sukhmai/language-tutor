import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { TokenSchema, type Token } from '../gen/text/v1/text_pb';
import { stageCandidates } from './excerptWords';

function token(position: number, lemma: string, pos: string, frequencyRank: number): Token {
	return create(TokenSchema, { position, surface: lemma, lemma, pos, frequencyRank, lexemeId: `lx-${lemma}` });
}

describe('stageCandidates', () => {
	const tokens = [
		token(0, 'panadería', 'NOUN', 6820),
		token(1, 'estar', 'VERB', 14),
		token(2, 'rato', 'NOUN', 1740),
		token(3, 'de', 'ADP', 1),
		token(4, 'terraza', 'NOUN', 4930),
		token(5, 'panadería', 'NOUN', 6820),
		token(6, 'Madrid', 'NOUN', 0),
		token(7, '.', 'PUNCT', 0)
	];

	it('keeps the rarest unsaved content words, in passage order', () => {
		expect(stageCandidates(tokens, { 'lx-estar': 'known' }, 2)).toEqual([
			{ key: 'lx-panadería', lemma: 'panadería', position: 0 },
			{ key: 'lx-terraza', lemma: 'terraza', position: 4 }
		]);
	});

	it('dedupes by vocabulary key, skips function words and puts unranked words last', () => {
		expect(stageCandidates(tokens, {}, 8).map((w) => w.lemma)).toEqual([
			'panadería',
			'estar',
			'rato',
			'terraza',
			'Madrid'
		]);
		expect(stageCandidates(tokens, {}, 4).map((w) => w.lemma)).not.toContain('Madrid');
	});
});
