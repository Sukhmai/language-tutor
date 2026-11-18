// Word Storm: the learner's level, kept on the device. Mirrors the persisted
// ability estimate in backend/scripts/storm_sim.py: a Gaussian over ln(rank),
// where the mean is the rank at which the learner gets ~50% of words right.
// Each finished run updates it from every answer (hits and misses) as one
// Bayesian batch, and the next run's plateau is placed relative to it. No
// account is needed; with nothing stored the server climbs past any level and
// the first run finds it.

export type LevelEstimate = { mean: number; sd: number; runs: number };

// P(correct | word of rank r, level θ) = guess + (1-guess-slip) · σ((θ − ln r)/s)
const GUESS = 0.02;
const SLIP = 0.03;
const SHARPNESS = 0.7;
const PRIOR = { mean: Math.log(400), sd: 1.3 };
const MIN_SD = 0.25;
// Variance added between runs so the estimate can still move.
const DRIFT_VAR = 0.01;
const GRID_MIN = 2.5;
const GRID_MAX = 10;
const GRID_STEP = 0.05;
const GRID = Array.from(
  { length: Math.round((GRID_MAX - GRID_MIN) / GRID_STEP) + 1 },
  (_, i) => GRID_MIN + i * GRID_STEP
);

function pCorrect(theta: number, lnRank: number): number {
  return GUESS + (1 - GUESS - SLIP) / (1 + Math.exp(-(theta - lnRank) / SHARPNESS));
}

/** Rank where the learner gets ~50% right. */
export function levelRank(e: LevelEstimate): number {
  return Math.round(Math.exp(e.mean));
}

/**
 * Fold a finished run into the estimate. `prev` null starts from the prior.
 * Skips and misses count the same (both are "didn't know it").
 */
export function updateLevel(
  prev: LevelEstimate | null,
  results: readonly { rank: number; ok: boolean }[]
): LevelEstimate {
  const start = prev ?? { ...PRIOR, runs: 0 };
  const post = GRID.map((g) => Math.exp(-0.5 * ((g - start.mean) / start.sd) ** 2));
  for (const r of results) {
    if (!(r.rank >= 1)) continue;
    const lr = Math.log(r.rank);
    for (let i = 0; i < GRID.length; i++) {
      const p = pCorrect(GRID[i], lr);
      post[i] *= r.ok ? p : 1 - p;
    }
    // Keep the numbers away from underflow over long runs.
    const top = Math.max(...post);
    for (let i = 0; i < post.length; i++) post[i] /= top;
  }
  const total = post.reduce((a, b) => a + b, 0);
  const mean = post.reduce((a, p, i) => a + p * GRID[i], 0) / total;
  const variance = post.reduce((a, p, i) => a + p * (GRID[i] - mean) ** 2, 0) / total;
  return {
    mean,
    sd: Math.max(Math.sqrt(variance + DRIFT_VAR), MIN_SD),
    runs: start.runs + (results.length > 0 ? 1 : 0)
  };
}

export function parseLevel(raw: string | null): LevelEstimate | null {
  if (!raw) return null;
  try {
    const v = JSON.parse(raw);
    if (
      Number.isFinite(v?.mean) &&
      Number.isFinite(v?.sd) &&
      v.mean >= GRID_MIN &&
      v.mean <= GRID_MAX &&
      v.sd > 0
    ) {
      return { mean: v.mean, sd: Math.max(v.sd, MIN_SD), runs: Math.max(0, Math.round(v.runs) || 0) };
    }
  } catch {
    // Corrupt entry: treat as unknown.
  }
  return null;
}

const levelKey = (language: string) => `storm.level.v1.${language}`;

// Browser storage can be missing or throw (private windows, blocked data), so
// every read and write is best-effort and the game works without it.
function read(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}
function write(key: string, value: string | null) {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    // Not persisted; the next run just starts from the prior.
  }
}

export const loadLevel = (language: string) => parseLevel(read(levelKey(language)));
export const saveLevel = (language: string, e: LevelEstimate) =>
  write(levelKey(language), JSON.stringify(e));
