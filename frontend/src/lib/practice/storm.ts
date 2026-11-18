// Word Storm (/practice/storm): pure mechanics and grading. Values follow
// lichess Puzzle Storm (lila ui/storm/src/config.ts, ui/lib/src/puz/combo.ts):
// 3:00 clock, −10s per miss, streak bonuses at 5/12/20/30, then +10s every
// further 10.

export const STORM_SECONDS = 180;
export const STORM_MALUS = 10;

/** [streak threshold, bonus seconds] in ascending order. */
export const COMBO_LEVELS: readonly [number, number][] = [
  [5, 3],
  [12, 5],
  [20, 7],
  [30, 10],
];
const LAST = COMBO_LEVELS[COMBO_LEVELS.length - 1];
// Past the last level the bonus repeats every (last − previous) answers.
const REPEAT = LAST[0] - COMBO_LEVELS[COMBO_LEVELS.length - 2][0];

/** Seconds earned on reaching `streak`, or 0 when it isn't a bonus step. */
export function comboBonus(streak: number): number {
  if (streak >= LAST[0]) return (streak - LAST[0]) % REPEAT === 0 ? LAST[1] : 0;
  return COMBO_LEVELS.find(([at]) => at === streak)?.[1] ?? 0;
}

/** Progress (0–1) from the last reached bonus step toward the next one. */
export function comboProgress(streak: number): number {
  if (streak >= LAST[0]) return ((streak - LAST[0]) % REPEAT) / REPEAT;
  let from = 0;
  for (const [at] of COMBO_LEVELS) {
    if (streak < at) return (streak - from) / (at - from);
    from = at;
  }
  return 0;
}

/** Lowercase, strip accents, keep letters/digits/spaces, collapse spaces. */
export function normalizeAnswer(s: string): string {
  return s
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s]/gu, " ")
    .replace(/\s+/g, " ")
    .trim();
}

const LEADING_FILLER = /^(?:to|the|a|an) /;

function stripFiller(s: string): string {
  const stripped = s.replace(LEADING_FILLER, "");
  return stripped === "" ? s : stripped;
}

function stripNotes(s: string): string {
  // Dictionary senses carry usage notes: "to have (transitive, literally)",
  // "to have to [with que (+ infinitive)]". Parens can nest.
  let out = s.replace(/\[[^\]]*\]/g, " ");
  let prev = "";
  while (prev !== out) {
    prev = out;
    out = out.replace(/\([^()]*\)/g, " ");
  }
  return out;
}

/**
 * The meaning a sense actually gives, for senses that lead with a pointer to
 * another entry (see analyzer/scripts/sense_pointers.py):
 * "female equivalent of chico: girl" → "girl",
 * "ellipsis of bajón de electricidad (“power outage”)" → "power outage".
 * Anything else is returned as is.
 */
export function senseMeaning(sense: string): string {
  const quoted = sense.match(/\(“([^”]+)”\)/);
  if (quoted && /^[^“]*\bof\b/i.test(sense)) return quoted[1];
  // Only a short lead ("female equivalent of chico") is a pointer; a long
  // one is a definition that happens to use a colon.
  const colon = sense.indexOf(": ");
  return colon > 0 && sense.slice(0, colon).trim().split(/\s+/).length <= 6
    ? sense.slice(colon + 2)
    : sense;
}

function glossParts(sense: string): string[] {
  return stripNotes(senseMeaning(sense))
    .split(/[;,/]/)
    .map((p) => p.replace(/\s+/g, " ").trim())
    .filter(Boolean);
}

/**
 * Every normalised answer the senses accept. A sense like "to have; to
 * possess (transitive)" or "of / from" lists several glosses.
 */
export function acceptedAnswers(senses: string[]): Set<string> {
  const out = new Set<string>();
  for (const sense of senses) {
    for (const part of glossParts(sense)) {
      const n = stripFiller(normalizeAnswer(part));
      if (n) out.add(n);
    }
  }
  return out;
}

export function gradeAnswer(attempt: string, senses: string[]): boolean {
  const n = stripFiller(normalizeAnswer(attempt));
  return n !== "" && acceptedAnswers(senses).has(n);
}

/**
 * Short gloss for display: the primary sense's first two glosses of at most
 * two words, notes removed (mirrors backend/internal/storm/gloss.go). Runs
 * saved before that filter may have none, so they fall back to the first two.
 */
export function displayGloss(senses: string[]): string {
  if (senses.length === 0) return "";
  const parts = glossParts(senses[0]);
  const short = parts.filter((p) => stripFiller(p).split(" ").length <= 2);
  return (short.length > 0 ? short : parts).slice(0, 2).join(", ");
}

export function formatClock(seconds: number): string {
  const s = Math.max(0, Math.ceil(seconds));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

export type StormScores = {
  allTime: number;
  month: number;
  week: number;
  today: number;
};

export type StormWord = {
  lemma: string;
  pos: string;
  rank: number;
  senses: string[];
  /** The learner's saved word, for the recap link; "" when unsaved. */
  userWordId: string;
};

export type StormResult = {
  lemma: string;
  userWordId: string;
  rank: number;
  senses: string[];
  ok: boolean;
  /** What was typed; "" for a skip. */
  attempt: string;
  ms: number;
};

/**
 * Languages Word Storm can be played in: every language with a word pool
 * glossed in English. Storm assumes an English speaker, so English itself is
 * not offered.
 */
export const stormLanguages = ['es', 'fr', 'de', 'it'] as const;
export type StormLanguage = (typeof stormLanguages)[number];
export const STORM_LANGUAGE_COOKIE = 'storm_lang';

export function isStormLanguage(value: unknown): value is StormLanguage {
	return (stormLanguages as readonly unknown[]).includes(value);
}
