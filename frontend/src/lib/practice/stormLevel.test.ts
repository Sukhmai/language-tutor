import { describe, expect, it } from 'vitest';
import {
  levelRank,
  parseLevel,
  updateLevel
} from './stormLevel';

// A learner who knows every word below `knows` and misses everything above.
function run(knows: number, ranks: number[]) {
  return ranks.map((rank) => ({ rank, ok: rank <= knows }));
}
// Climbs from rank 15 to ~6,700, well past any learner's edge below.
const ladder = Array.from({ length: 65 }, (_, i) => Math.round(15 * 1.1 ** i));

describe('updateLevel', () => {
  it('lands near where a learner stops knowing words', () => {
    const e = updateLevel(null, run(1700, ladder));
    expect(levelRank(e)).toBeGreaterThan(900);
    expect(levelRank(e)).toBeLessThan(3500);
  });

  it('moves up on hard hits and down on easy misses', () => {
    const base = updateLevel(null, []);
    const up = updateLevel(base, [{ rank: 4000, ok: true }, { rank: 3000, ok: true }]);
    const down = updateLevel(base, [{ rank: 40, ok: false }, { rank: 80, ok: false }]);
    expect(up.mean).toBeGreaterThan(base.mean);
    expect(down.mean).toBeLessThan(base.mean);
  });

  it('gets steadier with more runs but never collapses', () => {
    let e = updateLevel(null, run(1700, ladder));
    const first = e.sd;
    for (let i = 0; i < 10; i++) e = updateLevel(e, run(1700, ladder));
    expect(e.sd).toBeLessThan(first);
    expect(e.sd).toBeGreaterThanOrEqual(0.25);
    expect(e.runs).toBe(11);
  });

  it('converges on a stable level across repeated runs', () => {
    let e = updateLevel(null, run(2000, ladder));
    const after1 = levelRank(e);
    for (let i = 0; i < 6; i++) e = updateLevel(e, run(2000, ladder));
    expect(levelRank(e) / after1).toBeGreaterThan(0.67);
    expect(levelRank(e) / after1).toBeLessThan(1.5);
  });

  it('an empty run changes nothing but the drift', () => {
    const e = updateLevel(null, run(1700, ladder));
    const same = updateLevel(e, []);
    // Re-fitting a Gaussian on the grid shifts the mean a hair.
    expect(same.mean).toBeCloseTo(e.mean, 1);
    expect(same.runs).toBe(e.runs);
  });

  it('survives a very long run without underflow', () => {
    const long = Array.from({ length: 400 }, (_, i) => ({ rank: 30 + i * 20, ok: i % 3 !== 0 }));
    const e = updateLevel(null, long);
    expect(Number.isFinite(e.mean)).toBe(true);
    expect(Number.isFinite(e.sd)).toBe(true);
  });
});

describe('stored values', () => {
  it('rejects corrupt level entries', () => {
    expect(parseLevel(null)).toBeNull();
    expect(parseLevel('not json')).toBeNull();
    expect(parseLevel('{"mean":"x","sd":1}')).toBeNull();
    expect(parseLevel('{"mean":99,"sd":1}')).toBeNull();
    expect(parseLevel('{"mean":7.4,"sd":0.4,"runs":3}')).toEqual({ mean: 7.4, sd: 0.4, runs: 3 });
  });

});
