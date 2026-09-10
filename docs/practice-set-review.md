# Practice set review — full per-exercise recap

**Status:** implemented — see "Implementation notes" at the end for deviations
**Task origin:** the recap's "Words Reviewed" section shows example sentences
with the target word bolded — it tells you what the words *mean*, not what you
*did*, and largely duplicates each word's `/vocab/[id]` page. Goal: show, per
exercise, the type, the prompt, your answer, the correct answer, right/wrong,
and latency.

## Data availability

Almost everything needed is already persisted. One field is missing.

### `practice_session_items` (migration 00007, `item_type` added in 00008)

| column | use |
| --- | --- |
| `position` | exercise order within the set |
| `section` | `warmup` \| `focus` \| `transfer` |
| `item_type` | `review` \| `production` |
| `review_card_id` | join key to `evidence_events` / `review_cards` |
| `was_new` | first-ever exposure of the word |
| `card_payload` JSONB | **answer-safe `ReviewCard` snapshot shown to the learner** — `protojson`-marshaled (`practice_sessions.go:186`). Carries `prompt_translation`, the sentence snippet + rune offsets, MCQ `options`, mode. |
| `completed_at` | when the item was answered |

### `evidence_events` (migration 00001), joined via `review_card_id`, `source = 'scheduled_review'`, within `[session.created_at, session.end_at]`

| column | use |
| --- | --- |
| `skill` | stable exercise-type identifier |
| `target_form` | **the correct answer** |
| `outcome` | 0–1, may be fractional |
| `weight` | evidence weight |
| `latency_ms` | answer latency |
| `mastery_after` | composite snapshot (already used for strength transitions) |
| `created_at` | ordering; a word can have **multiple** rows in one set (retries / multi-step). `GetPracticeSetRecap` already collapses via `bool_and(outcome >= 1.0)` + `COUNT(*) AS ev_count`. |
| `metadata` JSONB | **written as `'{}'` today — unused** (`vocab.go:1631`). Natural home for the submitted answer with no migration. |

### The gap: the learner's submitted answer is never stored

`SubmitAnswer` (`vocab.go:1362`) grades `req.Msg.Answer` per mode
(`RECOGNITION`, `TYPED_RECOGNITION`, `RECALL`; `PRODUCTION` → `SubmitProduction`),
computes `correctAnswer` and `answerMatch` (`canonical` \| `dictionary_alternative`
\| `none`), then **discards the raw input**. Production answers *are* stored, in
`production_attempts.answer`.

## Current recap RPC

`GetPracticeSetRecap` → `repeated PracticeRecapWord` (`practice.sql:48`,
`practice_hub.go:555`). One row per item but **word-centric**: `lemma`,
`outcome` (`correct` \| `wrong` \| `held`), `strength_from/to`, `next_review_at`,
one `example_sentence` + offsets. Drops exercise type, prompt, both answers,
latency.

## Options

### A — extend the recap response (recommended)

A review item is (today) 1 word ≈ 1 evidence row. Add a nested
`repeated PracticeRecapAttempt` to `PracticeRecapWord` (or flat fields if we
commit to one attempt per row):

```
message PracticeRecapAttempt {
  string skill          = 1;  // exercise-type id
  string prompt         = 2;  // resolved from card_payload
  string your_answer    = 3;  // NEW persisted field
  string correct_answer = 4;  // evidence_events.target_form
  bool   correct        = 5;  // outcome >= 1.0
  int32  latency_ms     = 6;
}
```

Keep the word manifest as the at-a-glance top layer; render attempts as a
collapsible detail row under each manifest row. Replaces `.reviewed` /
`.sentences`.

- **Pro:** least churn — the recap query already does the item↔word↔evidence
  join; only new selects + one persisted field.
- **Con:** stays word-shaped; a future non-word exercise (grammar drill not
  tied to a saved word) doesn't fit cleanly.

### B — new item-centric RPC

`GetPracticeSetReview` → `repeated PracticeReviewItem` ordered by `position`,
each fully self-describing and independent of `user_words`.

- **Pro:** right model if items stop being 1:1 with words.
- **Con:** a second recap-shaped endpoint + query to keep in sync with the
  first; more proto.

**Recommendation:** A now, using the nested-attempt shape so it can absorb B's
model later without a breaking change.

## Work for Option A

1. **Persist the answer.** `SubmitAnswer`: write `req.Msg.Answer` (trimmed,
   length-capped) + `answerMatch` into `evidence_events.metadata` JSONB — no
   migration. Consider a real `submitted_answer TEXT` column instead if we ever
   need to query on it (cleaner, but a migration).
2. **Query.** Extend `GetPracticeSetRecap` (or add `GetPracticeSetReviewItems
   :many`) to also select `ee.skill`, `ee.target_form`, `ee.latency_ms`,
   `ee.metadata ->> 'answer'`, `psi.card_payload`, `psi.item_type`, ordered by
   `psi.position`. Decide multi-evidence handling (array vs terminal attempt).
3. **Proto + codegen.** Add the message/fields; `buf generate` (Go + connect-py
   + TS) from repo root.
4. **Frontend.** Collapsible per-item detail in the recap; retire the
   example-sentence block (or fold the sentence into the cloze prompt via the
   existing `sentenceParts`). New i18n keys for "your answer" / "correct
   answer"; exercise-type labels can extend the existing
   `vocabReviewType*` strings (`en.json:285`).
5. **Tests.** `practice_hub` recap test for the new fields; `answer_test.go`
   for the metadata write.

## Decisions

1. **Retries — terminal attempt only.** The recap shows the last evidence row
   per item; earlier close/retry rows are not surfaced.
2. **Replace the example-sentence section entirely.** No `.reviewed` /
   `.sentences` block. Each per-item row is a link to `/vocab/[userWordId]`
   (same target the manifest rows already use) so the sentence-in-context view
   is one click away rather than inline.
3. **Fold production into the list.** Production items render as one more row
   (type = production, "your answer" = the submitted sentence, plus the
   Gemini score/feedback). Retire the standalone production-result card.
4. **Dedicated column, not `metadata` JSONB.** Add
   `evidence_events.submitted_answer TEXT NOT NULL DEFAULT ''` via a goose
   migration. Cleaner typing, queryable later, and the migration file for the
   pre-launch schema is edited in place per repo convention.

## Implementation steps

1. **Schema.** goose migration: `ALTER TABLE evidence_events ADD COLUMN
   submitted_answer TEXT NOT NULL DEFAULT ''`. (Pre-launch: fold into the
   existing evidence_events migration rather than a new file if that matches
   how the surrounding migrations are being kept.)
2. **Persist.** `SubmitAnswer` (`vocab.go`) — pass `req.Msg.Answer` (trimmed,
   length-capped, e.g. 512 chars) into `InsertEvidenceEventParams`. Regenerate
   sqlc. Production path already has `production_attempts.answer`; no change.
3. **Query.** Rework `GetPracticeSetRecap` to be item-centric and ordered by
   `psi.position`. Per row add: `ee.skill`, `ee.target_form`,
   `ee.submitted_answer`, `ee.latency_ms`, `ee.outcome >= 1.0 AS correct`,
   `psi.item_type`, and the prompt from `psi.card_payload`. Terminal attempt =
   `DISTINCT ON (psi.id) ... ORDER BY psi.id, ee.created_at DESC`. Left-join
   production items to their `production_attempts` row.
4. **Proto + codegen.** Replace / extend `PracticeRecapWord` with per-exercise
   fields (keep `lemma`, `user_word_id`, `strength_from/to`, `next_review_at`
   for the row header + link; add `skill`, `prompt`, `submitted_answer`,
   `correct_answer`, `correct`, `latency_ms`, `item_type`, and the production
   score/feedback fields). `buf generate` from repo root.
5. **Frontend.** `/practice/[sessionId]/+page.svelte` — replace `.reviewed`
   block with the per-item list. Each row: exercise-type label, prompt (cloze
   rendered via existing `sentenceParts`), your answer vs correct answer,
   correct/incorrect mark (reuse the green/red + wavy-underline treatment),
   latency; whole row links to `/vocab/[userWordId]`. Production row shows the
   sentence + score/feedback inline. New i18n keys; extend `vocabReviewType*`
   (`en.json:285`) for the type labels.
6. **Tests.** `practice_hub` recap test for the new shape; `answer_test.go` /
   API test for the `submitted_answer` write.

## Implementation notes (as built)

- **Separate query, not a rework.** Added `GetPracticeSetReviewItems :many`
  (`backend/db/queries/practice.sql`) rather than extending `GetPracticeSetRecap`.
  The manifest query's strength-transition logic is intricate and unrelated;
  keeping them apart is lower risk. Terminal attempt via
  `DISTINCT ON (psi.id) ... ORDER BY psi.id, ee.created_at DESC, ee.id DESC`.
- **Schema.** `submitted_answer TEXT NOT NULL DEFAULT ''` added to the
  `evidence_events` block in `00001_init.sql`; applied to the running dev DB
  with `ALTER TABLE ... ADD COLUMN IF NOT EXISTS` since 00001 was already up.
  Written by `SubmitAnswer` only (capped at 512 runes, `cappedSubmittedAnswer`);
  production answers still come from `production_attempts.answer`.
- **Proto.** New `PracticeReviewItem` + `GetPracticeSetRecapResponse.review_items
  = 13`. No `skill` field — the frontend's type label goes through
  `masteryEventKind` on `mode` + a synthetic source, which is enough.
- **Handler.** `practice_hub.go` maps rows to `review_items`; `reviewItemPrompt`
  rebuilds the prompt from the unmarshaled `card_payload` per mode. Production
  rows carry `production_points/feedback/correction`.
- **Frontend.** `/practice/[sessionId]/+page.svelte` — `.reviewed` /
  `.sentences` block replaced by `.review-items` (`<ol>` by position). Each row
  links to `/vocab/[userWordId]` when present. Production folded in, driven by
  the existing `productionResult` + `pollProduction` polling state; the
  standalone `.production-result` section is gone. New keys:
  `practiceRecapExercisesHeading`, `practiceRecapNoAnswer` (en + es).
- **Tests.** `TestReviewItemPrompt` (unit, pure helper). No handler-level DB
  test — this handler calls `h.db` concretely and the repo has no integration
  harness for it; would need an interface seam first.
- **Not done / follow-ups:** recognition `options` are carried in the proto but
  not rendered (submitted-vs-correct covers it); latency is shown for review
  items only; `es` strings are a first pass.
