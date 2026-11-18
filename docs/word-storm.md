# Word Storm

A lichess-Puzzle-Storm-style vocab sprint at `/practice/storm`. It's an experiment to find out whether the mechanics are fun. The learner has 3:00 to translate lemmas into their gloss language. The words start very common and get rarer along the frequency rank. Design handoff: `design_handoff_word_storm` (README + playable prototype).

## Mechanics

The values below were checked against lila `ui/storm/src/config.ts` and `ui/lib/src/puz/{combo,clock}.ts` on 2026-11-11.

- **Clock.** The run lasts 180 s. The clock starts on the first keystroke or the first answer, and shows dimmed until then.
- **Streak bonuses.** Streaks of 5, 12, 20 and 30 add +3, +5, +7 and +10 s. Past 30, every further 10 adds another +10 s with no cap.
- **Misses.** A miss or a skip (`⌘↵`/`Ctrl↵`) costs −10 s and resets the streak. There's no retry, and the next word follows immediately.
- **Ending.** A run ends when the clock hits 0, or when all 250 words are used (`storm.RunLength`; there is no difficulty ceiling, so a master must not run out). `Esc`/Exit mid-run returns to the start screen and the run is not recorded.
- **Difficulty ramp.** See [Difficulty ramp](#difficulty-ramp) below.
- **Word pool.** The pool is `probe_lexemes` (names and subtitle noise removed) joined to each lemma's primary lexeme and its canonical senses in the gloss language. It's cached in memory per language pair for the life of the API process, so a reseed needs a restart.
- **Grading** (`frontend/src/lib/practice/storm.ts`).
  - Grading happens client-side, so answers are instant.
  - Dictionary senses are messy ("to have; to possess (transitive)", "of / from"). Each one is expanded into candidates: strip `(…)`/`[…]` notes, split on `; , /`, then normalise (lowercase, strip accents and non-letters, drop a leading to/the/a/an, collapse spaces).
  - A match must be exact after normalising.
  - A bare article survives normalising when it is the whole gloss (`el` → "the").

## Difficulty ramp

Replaced the original fixed curve (`3·1.19ⁿ·U(0.65,1.35)`), which had a near-identical opening every run and skipped hundreds of ranks per word late on. The shape is now **warm up, then hold**: start on words the learner certainly knows (to build a streak and bank clock), climb over a few words to a **plateau just below their edge**, and stay there. The rest of the run is coin flips decided by gaps in their own knowledge, and where the plateau sits decides what share of words they know.

- **Picker** (`backend/internal/storm/ramp.go`, `storm.Pick`). The pointer rises linearly in ln(rank) from `StartRank` to `exp(ln(level) + PlateauOffset)` over `WarmupWords` words, then stays flat. Each target gets uniform `±Jitter` in ln(rank), and the pick is the unused lemma with the nearest `log(rank)`. The whole run is still picked up front, so the client never waits.
- **Level** is the rank at which the learner gets ~50% right. It lives **on the device** (`localStorage`, one per language) as a Gaussian over ln(rank), so anonymous players need no account. `frontend/src/lib/practice/stormLevel.ts` folds every finished run into it as one Bayesian batch (hits and misses; skips count as misses). `StartStormRequest.level_rank` carries it to the server.
- **No stored level (first run)**: the ramp keeps climbing log-linearly to rank 3000 over 40 words and carries on, so the run itself finds the level. There is deliberately no placement quiz.
- **No ceiling.** Nothing caps the climb except the pool's top rank (~9k lemmas). A master's streak ends in the pool's tail, which may be noisy.
- **Tuning.** Settled by play on 2026-11-17: `plateau_offset` −0.5 (≈65% known), `warmup_words` 10, `start_rank` 15, `jitter` 0.6 (`storm.DefaultParams`). The debug panel that set them is gone. `StartStormRequest.tuning` still exists, is clamped server-side, and nothing in the frontend sends it; it is there to try other values again.
- **Simulator** (`backend/scripts/storm_sim.py`, run with the analyzer venv: it needs numpy). It models learners as a logistic over ln(rank) and plays the real Storm rules. Modes: default (system tables), `dist`, `dials`, `theory`. What it found: at a plateau a 30+ streak needs ~85% known per word, plateau-at-the-edge drains the clock after ~30 answers, and widening `jitter` only hurts streaks. Per-run randomness in ramp speed makes big runs, but they are easy-runway runs, not deep ones, so it is not built.
- **Not built / untested**: in-run adaptation (the whole run is picked from the stored level, and the simulator suggests persistence does the adaptive work, but a frozen estimate within a run was never simulated); a bad first run (AFK, or all typos) will skew the stored level until later runs correct it.

## Data

- `storm_runs` (migration `00005_storm_runs.sql`) holds one row per started run. It stores the picked `words`, plus `score`/`best_streak`/`answered`/`results`/`finished_at` on finish.
- Highscores are the `MAX(score)` of finished runs: all-time, and since local midnight, Monday and the 1st of the month. The boundaries are computed in Go in the request's timezone.
- `FinishStorm` trusts the client's `ok` flags. It only checks that the results walk the run's own word list in order, and that a run finishes once. Score and best streak are derived server-side from the results.
- RPCs on `practice.v1.PracticeService`: `StartStorm`, `FinishStorm`, `GetStormHighscores`.

## Decisions

- **Low-weight mastery evidence.** Since 2026-11-17, `FinishStorm` saves every answered or skipped word into `user_words` and records it through `learner.Record`. It uses `source='storm'`, skill `cued_recall` (the same as typed recognition in review) and weight 0.2. A skip counts as a miss. All of this is written in the same transaction as `FinishStormRun`, so a run's evidence is written once. See docs/learner-state-platform.md.
- **Typed mode only.** The prototype's 4-option choice mode (keys 1–4, distractors from nearby frequency and the same POS) is deferred.
- **Language.** The page plays the root layout's active-course language, because it renders outside the practice shell (`isBarePracticePath`).

## Known gaps

- Interactive play hasn't been verified in a browser (animations, sounds, focus, themes, the 700 px layout). The server flow was exercised end to end as a guest.
- Choice mode, and storm-specific analytics events, are not built.
- Migration numbering: `shorts-product` has dev-only migrations 00005–00014, which will be squashed and renumbered after this ships. A dev DB that already has them needs `storm_runs` created by hand, because goose already records a version 5.
