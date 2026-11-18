import { fail } from "@sveltejs/kit";
import { getPracticeClient } from "$lib/server/practiceClient";
import { getVocabClient } from "$lib/server/vocabClient";
import { forecastTimezone } from "$lib/server/timezone";
import {
  STORM_LANGUAGE_COOKIE,
  isStormLanguage,
  type StormLanguage,
  type StormScores,
} from "$lib/practice/storm";
import type { Actions, PageServerLoad } from "./$types";

const NO_SCORES: StormScores = { allTime: 0, month: 0, week: 0, today: 0 };

function plainScores(h: StormScores | undefined): StormScores {
  return h
    ? { allTime: h.allTime, month: h.month, week: h.week, today: h.today }
    : NO_SCORES;
}

// Word Storm is played solo, often without touching the rest of the app, so
// its language is its own choice rather than the active course: `?lang=`, else
// the last one picked (cookie), else the learner's course language when Storm
// supports it, else Spanish. Playing is always from English.
export const load: PageServerLoad = async ({ locals, cookies, parent, url }) => {
  const requested = url.searchParams.get("lang");
  const remembered = cookies.get(STORM_LANGUAGE_COOKIE);
  let studyLanguage: StormLanguage;
  if (isStormLanguage(requested)) {
    studyLanguage = requested;
    cookies.set(STORM_LANGUAGE_COOKIE, requested, {
      path: "/",
      maxAge: 60 * 60 * 24 * 365,
      sameSite: "lax",
      httpOnly: false,
    });
  } else if (isStormLanguage(remembered)) {
    studyLanguage = remembered;
  } else {
    const course = (await parent()).studyLanguage;
    studyLanguage = isStormLanguage(course) ? course : "es";
  }
  const timezone = forecastTimezone(cookies.get("timezone"));
  let highscores = NO_SCORES;
  try {
    const res = await getPracticeClient(locals.userId).getStormHighscores({
      language: studyLanguage,
      timezone,
    });
    highscores = plainScores(res.highscores);
  } catch {
    // A failed read shows zeros; the game itself still works.
  }
  return { language: studyLanguage, highscores };
};

export const actions: Actions = {
  start: async ({ locals, request }) => {
    const form = await request.formData();
    const language = String(form.get("language") ?? "");
    // The learner's stored level (0 = unknown), from localStorage via the
    // browser; the Go side clamps it, so here it only needs to parse.
    const levelRank = Number(form.get("levelRank")) || 0;
    try {
      const res = await getPracticeClient(locals.userId).startStorm({
        language,
        levelRank,
      });
      return {
        runId: res.runId,
        words: res.words.map((w) => ({
          lemma: w.lemma,
          pos: w.pos,
          rank: w.rank,
          senses: [...w.senses],
          userWordId: w.userWordId,
        })),
      };
    } catch (err) {
      return fail(502, {
        message: err instanceof Error ? err.message : "start failed",
      });
    }
  },
  finish: async ({ locals, request, cookies }) => {
    const form = await request.formData();
    const runId = String(form.get("runId") ?? "");
    let results: { lemma: string; ok: boolean; attempt: string; ms: number }[];
    try {
      results = JSON.parse(String(form.get("results") ?? "[]"));
    } catch {
      return fail(400, { message: "bad results" });
    }
    try {
      const res = await getPracticeClient(locals.userId).finishStorm({
        runId,
        timezone: forecastTimezone(cookies.get("timezone")),
        results: results.map((r) => ({
          lemma: String(r.lemma),
          ok: Boolean(r.ok),
          attempt: String(r.attempt ?? ""),
          ms: Math.max(0, Math.round(Number(r.ms) || 0)),
        })),
      });
      return {
        score: res.score,
        previous: plainScores(res.previous),
        highscores: plainScores(res.highscores),
        userWordIds: { ...res.userWordIds },
      };
    } catch (err) {
      return fail(502, {
        message: err instanceof Error ? err.message : "finish failed",
      });
    }
  },
  // The recap sheet's mastery column: the same GetWordDetail /vocab/[id]
  // reads, fetched when a row is opened. Called only after `finish`, so the
  // run's own evidence is already in the history.
  detail: async ({ locals, request }) => {
    const form = await request.formData();
    const language = String(form.get("language") ?? "");
    const userWordId = String(form.get("userWordId") ?? "");
    if (!userWordId) return fail(400, { message: "no word" });
    try {
      const detail = await getVocabClient(locals.userId).getWordDetail({
        language,
        userWordId,
      });
      return { detail };
    } catch (err) {
      return fail(502, {
        message: err instanceof Error ? err.message : "detail failed",
      });
    }
  },
};
