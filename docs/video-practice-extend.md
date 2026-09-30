# Video practice: 4 → 10 items

A video set used to be exactly four items (shadow *or* dictation, one
comprehension question, one meaning, one use). The review sets it replaced
were ten cards, which felt right. This extends a video set to ten items
around the same excerpt by (A) using more of the existing kinds and (B)
bringing two review exercises that already exist in the runner UI
(`recognition`, and `cloze`, the review runner's recall card) onto the excerpt.

## Composition

Built by `videopractice.Plan` (pure, unit-tested); `StartSet` only loads
inputs and inserts the result. Sections reuse the review runner's arc groups,
so the progress arc reads the same.

| Section | Item | Source | Graded by |
|---|---|---|---|
| warmup | dictation | shortest line (other than the shadow line) | exact match (normalized) |
| warmup | recognition | a word, ideally saved; 3 dictionary distractors via `vocab.BuildOptions` | option index |
| focus | cloze ×2 | a word blanked in its own excerpt sentence, translation as hint; verbs/saved preferred | `review.Compare`: exact or close (accent/1-typo) counts |
| focus | meaning ×2 | a word in context, unsaved preferred | translation or alternative |
| focus | comprehension ×2 | one model call returns N grounded questions | option index |
| production | use | a word, saved preferred | async model grading (unchanged) |
| transfer | shadow | shortest line ≤80 chars, audio only | pronunciation ≥60 |

Word items (recognition, cloze, meaning, use) use distinct lexemes and prefer
words not practiced in an earlier set from the same video. Words are
assigned in priority order (meaning, cloze, use, recognition, cloze, meaning)
so a short excerpt drops the least valuable items first instead of repeating
a word. Numbers ("1992" is tagged NOUN) and proper nouns (a capitalized word that
doesn't start its sentence; "París" is analyzed as a form of *parir*) are
never chosen. No audio means no shadow item; the dictation becomes "write a line
you remember", as before.

## Mastery evidence

Previously only `meaning` wrote evidence. Now, for saved words:
`meaning` and `recognition` → `meaning_recognition`; `cloze` → `cued_recall`
(same skill the review runner's recall card wrote).

## Comprehension slots

The worker fills every pending comprehension slot for the set in order. The
model is asked for N questions on different details; each is validated
independently (4 distinct options, evidence quoted from the excerpt) and
duplicates are dropped. Slots without a valid question are omitted.

`GetSet` omits a still-pending slot once every ready item before it is done,
which generalizes the old "once position 0 is complete" rule (identical for
existing four-item sets).

## Migration

`00009_video_practice_more_kinds.sql` widens `video_practice_items_kind_check`
to add `cloze` and `recognition`. Widening can't fail on existing rows; the
new constraint is added `NOT VALID` then validated. Down restores the narrow
list `NOT VALID`, so it never fails on rows created in the meantime.

## Rollout

One deploy, migration first (the deploy workflow runs goose before starting
services). Compatibility across the mixed window:

- Existing active sets keep their four items and finish normally; the new
  runner and worker handle them (one comprehension slot = N of 1).
- Old worker + new set: it writes the same question into both slots. The
  learner sees a duplicate question, but nothing breaks. Only during the deploy.
- New kinds require the new frontend; the frontend and API ship together.
