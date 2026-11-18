# Learner state as a platform

Status: Phase 1 implemented on `word-storm` (2026-11-17), and Word Storm is the
first product on it. Phases 2–3 are deferred until the products that need them are built.

## Why

We want to run many small products (Word Storm, Shorts, a LanguageTool
writing drill, …) on the same core: analyzer, frequency data,
translation. Each product should stand alone, but all of them should feed
**one** picture of the learner, so that any product benefits from what the
others learned, and so we can compare products by their effect on that
picture.

Before this change, learner state was shared in data but not in code:

- **The data model was already mostly product-neutral.**
  - `evidence_events` is an append-only log with `skill`, `source`,
    `outcome`, `weight`, `source_id` and `metadata`.
  - `word_mastery` is the per-skill projection.
  - `user_words.mastery_score/status` is a cache.
- **Every surface that changed mastery hand-copied the same seven steps.**
  1. Load the word's skill rows.
  2. Compute the prior composite.
  3. Upsert the skill row.
  4. Seed the skill's prior from the composite.
  5. Apply the evidence.
  6. Append the event.
  7. Refresh the cache.

  The copies lived in `VocabHandler.SubmitAnswer`, `applyVideoEvidence`,
  `HandleGradeVideoUse` and `HandleGradeProduction`. A new product would have
  needed a fifth copy, and the `shorts-product` branch had already forked one.

## Core model: an event log plus projections

```
 product handler ──(own tx)──► learner.Record ──► evidence_events   (source of truth, append-only)
                                              ├─► word_mastery      (projection: per-skill posterior)
                                              └─► user_words cache  (projection: composite + status)

 db/seed/recompute_mastery: replays evidence_events → rebuilds both projections
```

- **`evidence_events` is the truth.** Everything else about word knowledge
  can be rebuilt from it plus the probe and Anki priors. Products never
  write `word_mastery` or the `user_words` mastery cache directly.
- **`learner.Record(ctx, q, Evidence)`** (`backend/internal/learner`) is the
  only way evidence is written.
  - It runs inside the caller's transaction, so the product's own row (an
    attempt, a run, a card) and the evidence commit together.
  - It returns the composite before and after the evidence, plus the status.
  - It rejects malformed evidence (unknown skill, outcome outside [0,1],
    non-positive weight, no source) with `learner.ErrInvalidEvidence`.
- **The stored `weight` is final.** `recompute_mastery` now replays
  `evidence_events.weight` as stored, so per-product weighting survives a
  rebuild. Before, it re-derived the weight from `source`, which silently
  dropped video practice's retry and accent-slip weights.
- **Scheduling is not learner state.** FSRS `review_cards` belong to the
  scheduled-review product. They consume the composite; they do not define it.

## The product contract

A new product that wants to count toward the learner's state should:

1. **Name itself.** Add a `Source*` constant in `internal/mastery`, such as
   `storm`, `shorts_practice` or `writing_lab`. `source` is the product id,
   which is how we later attribute learning to products.
2. **Map exercises to skills.** Map each exercise kind to an existing skill:
   - `meaning_recognition`: did they recognise what it means?
   - `cued_recall`: can they produce it with a cue?
   - `free_composition`: can they use it unprompted?

   Put the exercise kind in `metadata.kind`. Add a new skill only when no
   existing one fits, and give it a `DifficultyWeight`.
3. **Choose a weight.** Use 1.0 for a deliberate, considered answer and less
   for fast or guessable ones. Stamp the final value on the evidence.
4. **Auto-save words.** Call `vocab.EnsureSavedLexeme` for any word it
   records evidence on, so the word appears in the learner's vocab list.
   Evidence requires a `user_words` row.
5. **Record evidence** through `learner.Record` in the same transaction as
   its own rows.
   - Use `SourceID` for the product's row, so that recaps can join back to it.
   - For idempotency against retried jobs, use a unique index on
     `(source, source_id)` the way `free_composition` does.
6. **Own its own tables.** Run state, scores and leaderboards (for example
   `storm_runs`) belong to the product.
7. **Get its own RPC surface.** That is its own proto package and Connect
   service (for example `storm.v1.StormService`), registered in the same
   `cmd/api` binary and using the shared auth interceptor. Storm currently
   piggybacks on `PracticeService` and should move out when it next changes.

Reading learner state is currently ad hoc: each product queries `user_words`,
`word_mastery` and `user_vocab_ability` itself. Phase 3 gives it a contract.

## Roadmap

### Phase 1: single write path (done)

- Added `internal/learner` with `Record`, `SkillStates` and a `Store`
  interface, and unit tests against an in-memory store.
- Moved the four writers onto `learner.Record`, with no behaviour change:
  - `SubmitAnswer`
  - video practice answers
  - video "use" grading
  - production grading
- Added `mastery.Source*` constants and `mastery.KnownSkill`.
- Changed `recompute_mastery` to replay the stored weight.

**Word Storm** (the first product on the contract): `FinishStorm` saves every
answered or skipped word and records it with `source='storm'`, skill
`cued_recall` (showing the word and typing its meaning is review's typed
recognition) and weight 0.2. A skip counts as a miss. This is written in the
same transaction as `FinishStormRun`, whose `finished_at` guard makes the
evidence write-once.

### Phase 2: schema for more products and more kinds of signal

This phase needs migration review, and every change is additive.

- **Source registry.** Either a CHECK on `evidence_events.source` or a small
  `evidence_sources` table, so a typo can't create a phantom product.
  Alternatively, rely on the Go constants plus validation in `Record`.
- **Product-aware recaps.** The recap and hub queries in
  `db/queries/practice.sql` hard-filter `source='scheduled_review'`.
  Parameterise them by source so each product can reuse them.
- **Signals that are not about a word.** Add `learner_observations`, written
  through `learner.Observe(...)`:

  | column | |
  |---|---|
  | `user_id`, `language` | |
  | `source` | product |
  | `kind` | `grammar_error`, `grammar_correct`, … |
  | `key` | e.g. LanguageTool rule or category id, or a curated grammar-point id |
  | `outcome`, `weight`, `source_id`, `metadata` | as in evidence_events |

  The LanguageTool writing product would write one row per matched rule
  (`outcome 0`) and use the analyzer's morphology to credit correct uses
  (`outcome 1`). A `grammar_mastery (user_id, language, key)` projection
  follows the same log-plus-projection rule, rebuilt by a recompute like
  words are.
- **Phrases.** Add `user_phrases`, keyed on a normalised lemma sequence, with
  `phrase_mastery`. This is deferred until a product needs it. It touches the
  same token-span model as the homographic-lemma note in `CLAUDE.md`.

### Phase 3: a read contract

Add `learner.v1.LearnerService` in the api binary, for products, the iOS app
and experiments:

- `GetWordStates(language, lexeme_ids[])` returns composite, status and
  per-skill scores in one batch.
- `GetLearnerProfile(language)` returns a level estimate, word counts by tier,
  weak skills and, later, weak grammar keys.
- `ListWeakWords(language, limit, skill?)` is what the next product should
  practise.

Writes stay in-process through `learner.Record`, not over RPC, so they
share the product's transaction.

## Open questions

- **Starting level for new words.** The probe quiz was removed on 2026-11-17.
  Every newly saved word now starts at the unverified baseline (0.35), and
  evidence moves it from there. Words seeded by past quizzes keep their
  priors. A future improvement is to start new words from a level estimate,
  for example Storm's frequency-rank level, instead of a flat baseline.
- **Shorts merge.** The `shorts-product` branch forked `applyVideoEvidence`
  to take a `source`. On merge, call `learner.Record` with
  `Source: "shorts_practice"` instead, and add the constant.
- **Priors outside the log.** Anki priors (and, historically, probe-quiz
  priors) are written straight to `word_mastery` (`CommitAnkiImport`). They are
  priors, not evidence, so this is acceptable. But it means "rebuild from the
  log" really means "rebuild from the log plus the stored priors". If priors
  multiply, they could become `learner.SeedPrior` with their own small log.
