# Video practice: adaptive, roster-driven sets

A video set used to be ten items planned when the set started
(`videopractice.Plan`), before the listen-first screen had even been shown.
The words the learner staged on listen-first were saved on Begin but never
changed which words the set practised, each word got exactly one exercise,
and a miss was final. Sets are now built around the learner's words and react
to every answer.

## Roster

Fixed once, by `BeginSet`, from the listen-first screen:

- **New words**: the staged chips (saved first by the BFF's `begin` action,
  exactly as a reader tap saves). At most `MaxNewWords` (4); the screen won't
  stage more, and only content words (NOUN/VERB/ADJ/ADV) can be staged.
- **Review words**: saved words in the excerpt, not yet `known`, weakest
  first (`ReviewCandidates`), at most `MaxReviewWords` (2). `GetSet` suggests
  them before Begin; the learner can drop any.

Stored in `video_practice_set_words`, one row per word with its ladder, rung,
misses and status (`active | learned | unfinished`).

## Ladder

Each word climbs the kinds it can do in this excerpt (`Ladder`):

| Rung | Kind | Evidence |
|---|---|---|
| recognition | pick the meaning | meaning_recognition |
| meaning | type the meaning in context | meaning_recognition |
| cloze | recall it into its sentence | cued_recall |
| use | write a sentence (stretch, one per set) | graded later |

Recognition needs distractors and cloze a usable sentence, so either can be
missing. Review words skip rungs whose skill is already ≥ 0.6 mastery.

- **Correct**: climb a rung. Clearing the last rung makes the word learned,
  except the first word to clear its ladder with no misses is stretched to
  `use` (one written sentence per set).
- **Miss**: drop a rung; the next card for that word is marked `again` and
  its evidence is weighted 0.5 (the answer was just shown). `MaxMisses` (3)
  leaves it unfinished.
- **Order**: `PickNext` works the roster round-robin (least recently asked
  first), so a missed word comes back after the others.
- **Cap**: `MaxWordCards` (16) word items per set; words still climbing are
  left unfinished for the review queue.

## Items

`StartSet` writes only the anchors: dictation at position 0, the two
comprehension slots and shadow line from `TailPosition` (1000). Word items
are created one at a time at positions 1, 2, … by `queueNextWordItem`, which
runs in the same transaction as `BeginSet`, `SubmitAnswer` and a skipped use
item, before the set's completion check. So there is only ever one
unanswered word item, and the client's "first ready, uncompleted item by
position" rule is unchanged. Attempts, idempotency, the recap and the
comprehension worker need no changes.

The runner shows the roster as the header strip (one group per word, one
segment per rung), "Again" on retries, a "learned" note when a word clears,
and learned / keep-practicing words on the complete screen and recap.

## Migration and rollout

`00011_video_practice_roster.sql` is additive: `video_practice_sets.adaptive`
(default false), `begun_at`, and the new roster table. One deploy, migration
first:

- Sets that already exist keep `adaptive=false` and finish on their static
  items. `LinkSavedWords` and the legacy runner paths stay for them.
- Every new set is adaptive. Frontend and API ship together, so no old
  client ever sees an adaptive set.
- Down drops the table and columns. Adaptive sets that were in progress then
  have no roster and will only show their anchor items, so roll back only
  alongside the previous API.
