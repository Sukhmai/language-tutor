import { describe, expect, it } from 'vitest';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { LibraryVideoSchema, type LibraryVideo as LibraryVideoProto } from '../gen/practice/v1/practice_pb.js';
import {
	actionExcerpt,
	excerptLabels,
	featuredVideo,
	firstLine,
	matchesFilter,
	readLibraryFilter,
	recapSetId,
	toLibraryVideo,
	videoBucket,
	videoStats
} from './library';

const excerpt = (tokenStart: number, tokenEnd: number) => ({
	tokenStart,
	tokenEnd,
	startMillis: tokenStart * 1000,
	endMillis: tokenEnd * 1000,
	hasAudio: true,
	text: `Hola ${tokenStart}. Segunda frase.`
});
const set = (
	setId: string,
	status: string,
	tokenStart: number,
	tokenEnd: number,
	extra: { correct?: number; graded?: number; up?: number; at?: string } = {}
) => ({
	setId,
	status,
	tokenStart,
	tokenEnd,
	startMillis: tokenStart * 1000,
	endMillis: tokenEnd * 1000,
	hasAudio: true,
	excerpt: `Hola ${tokenStart}.`,
	correctCount: extra.correct ?? 0,
	gradedCount: extra.graded ?? 0,
	movesUp: extra.up ?? 0,
	createdAt: extra.at ?? '2026-09-01T10:00:00Z',
	completedAt: status === 'completed' ? (extra.at ?? '2026-09-01T10:00:00Z') : ''
});
function video(over: MessageInitShape<typeof LibraryVideoSchema> = {}): LibraryVideoProto {
	return create(LibraryVideoSchema, {
		textId: 't1',
		threadId: 'th1',
		title: 'Video',
		url: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ',
		durationMillis: 100_000,
		createdAt: '2026-08-01T00:00:00Z',
		suggestions: [excerpt(0, 10), excerpt(20, 30), excerpt(40, 50)],
		...over
	});
}

describe('toLibraryVideo', () => {
	it('maps done, active, next and later excerpts', () => {
		const v = toLibraryVideo(
			video({
				sets: [
					set('a', 'active', 20, 30, { graded: 4, at: '2026-09-02T10:00:00Z' }),
					set('d', 'completed', 0, 10, { correct: 8, graded: 10, up: 3 })
				]
			})
		);
		expect(v.videoId).toBe('dQw4w9WgXcQ');
		expect(v.excerpts.map((e) => [e.index, e.state])).toEqual([
			[1, 'done'],
			[2, 'active'],
			[3, 'later']
		]);
		expect(v.excerpts[0]).toMatchObject({ correct: 8, answered: 10, setId: 'd', firstLine: 'Hola 0.' });
		expect(v.excerpts[1]).toMatchObject({ answered: 4, setId: 'a' });
		expect(v.lastPracticedAt).toBe('2026-09-02T10:00:00Z');
		expect(v.wordsMovedUp).toBe(3);
	});
});

describe('videoBucket and filters', () => {
	it('buckets by excerpt progress', () => {
		expect(videoBucket(toLibraryVideo(video()))).toBe('new');
		expect(videoBucket(toLibraryVideo(video({ sets: [set('a', 'active', 0, 10)] })))).toBe('progress');
		const done = toLibraryVideo(
			video({ suggestions: [excerpt(0, 10)], sets: [set('d', 'completed', 0, 10, { correct: 9, graded: 10 })] })
		);
		expect(videoBucket(done)).toBe('done');
		const processing = toLibraryVideo(video({ suggestions: [], processing: true }));
		expect(videoBucket(processing)).toBe('processing');
		expect(matchesFilter(processing, 'all')).toBe(true);
		expect(matchesFilter(processing, 'new')).toBe(false);
	});

	it('reads unknown filters as all', () => {
		expect(readLibraryFilter('done')).toBe('done');
		expect(readLibraryFilter('bogus')).toBe('all');
		expect(readLibraryFilter(null)).toBe('all');
	});
});

describe('videoStats and actions', () => {
	it('averages done scores and picks the unfinished excerpt first', () => {
		const v = toLibraryVideo(
			video({
				sets: [
					set('a', 'active', 40, 50),
					set('d2', 'completed', 20, 30, { correct: 6, graded: 10, at: '2026-09-03T00:00:00Z' }),
					set('d1', 'completed', 0, 10, { correct: 9, graded: 10 })
				]
			})
		);
		expect(videoStats(v)).toEqual({ done: 2, total: 3, avg: 7.5, words: 0 });
		expect(actionExcerpt(v)?.setId).toBe('a');
		expect(recapSetId(v)).toBe('d2');
	});
});

describe('featuredVideo', () => {
	it('prefers a recent unfinished excerpt, then a next-up one', () => {
		const fresh = toLibraryVideo(video({ textId: 'new', createdAt: '2026-09-10T00:00:00Z' }));
		const resuming = toLibraryVideo(video({ textId: 'res', sets: [set('a', 'active', 0, 10)] }));
		expect(featuredVideo([fresh, resuming])?.textId).toBe('res');
		expect(featuredVideo([fresh])?.textId).toBe('new');
		const done = toLibraryVideo(
			video({ suggestions: [excerpt(0, 10)], sets: [set('d', 'completed', 0, 10)] })
		);
		expect(featuredVideo([done])).toBeUndefined();
	});
});

describe('excerptLabels', () => {
	it('numbers superseded sets by the excerpt they overlap', () => {
		const v = toLibraryVideo(
			video({
				sets: [
					set('new', 'completed', 20, 30, { at: '2026-09-03T00:00:00Z' }),
					set('old', 'completed', 22, 31, { at: '2026-09-01T00:00:00Z' })
				]
			})
		);
		expect(excerptLabels([v])).toEqual({ new: { number: 2, total: 3 }, old: { number: 2, total: 3 } });
	});
});

describe('firstLine', () => {
	it('keeps the first sentence', () => {
		expect(firstLine('  ¿Qué tal?  Bien.  ')).toBe('¿Qué tal?');
		expect(firstLine('sin puntuación')).toBe('sin puntuación');
	});
});
