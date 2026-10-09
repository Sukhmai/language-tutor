# Removing the study pool

Status: implemented 2026-10-08, unknown list kept (chips lose the grip and `+`/`×`
controls; tap-to-jump and `+N` / `Show fewer` remain). `npm run check` and
`npm test` pass; **not browser-verified** (see Verification below).

## Why

Saving a word no longer creates practice, so the "add pool" (pick a preset,
drag unknown words in, press **Add · N words**) has no job. It is also the
densest copy surface in the app (see `docs/text-density-audit.md` §3).

## What "the pool" is

A client-only staging area in the study panel. The reader picks a preset
(Light / Steady / Deep), optionally drags chips between the pool and the
unknown list, then commits. Commit bulk-saves each word through the existing
`SaveWord` RPC. Undo fans out `RemoveWord`. Nothing is persisted server-side
until commit, and no backend or proto code is pool-specific.

## Decision needed first

**The unknown-word chip list** ("Unknown · N left", tap a chip to jump to its
next occurrence in the text) lives in the same component as the pool. Without
the pool, jump-to-next-occurrence is its only job.

- **Keep it (recommended).** It is a navigation feature, independent of
  saving. The diff stays mechanical: the list loses its drag grip and the
  pool above it, and nothing else changes. Revisit when you audit that panel.
- **Remove it too.** Larger diff (`unknownLexemes`, `StudyChip`, occurrence
  cycling, ~8 more message keys) and you lose a way to find unfamiliar words.

The steps below assume **keep**; the extra work for "remove" is in the last section.

## Delete outright

| What | Where |
|---|---|
| Commit/undo footer | `frontend/src/lib/StudyPoolCommit.svelte` (whole file, 295 lines) |
| Its mount | `StudyPanel.svelte` (import + `<StudyPoolCommit />`), `ReaderStudySheet.svelte` (import + `<StudyPoolCommit inSheet />`) |
| Bulk-save form action | `saveWords` in `lib/server/wordActions.ts`, plus `saveWords` in the imports and `actions` of `routes/+page.server.ts`, `routes/submit/+page.server.ts`, `routes/practice/session/+page.server.ts`, `routes/thread/[id]/+page.server.ts` |

## Edit

- **`TextReport.svelte`** (1155 lines). Remove the pool block and its logic:
  presets, `poolEdited` / `pendingPreset`, `applyPreset` / `choosePreset` /
  `addToPool` / `removeFromPool`, the prune and refill `$effect`s, drag state
  and handlers (`startDrag`, `moveDrag`, `endDrag`, the follower ghost), the
  `pool` section markup and its CSS (`.pool*`, `.presets`, `.preset`,
  `.rationale`, `.confirm-action`, `.ghost-pool`). The `chip` snippet stays but
  loses the grip, the `zone === 'pool'` branch and the add/remove buttons. Drop
  the `flip` import only if the unknown list no longer animates.
- **`studyReport.svelte.ts`**. Remove `#poolKeys`, `#draggingKey`,
  `#refillToken` and their getters and methods (`isPooled`, `setPool`,
  `addToPool`, `removeFromPool`, `clearPool`, `setDragging`, `requestRefill`),
  and the "add pool lives here too" paragraph in the header comment. **Keep**
  `slots`, `publish`, `release` and `applySenseStatus`: they drive live
  coverage, and the three invariants in the header still apply.
- **`textReport.ts`**. Remove `POOL_PRESETS`, `PoolPresetId`, `DEFAULT_PRESET`,
  the scoring block (`W_COUNT`, `W_RANK`, the weights/stoplist helpers,
  `scoreChip`, `selectPreset`), `CARDS_PER_NEW_WORD`, `poolCoverageGain`,
  `poolCardLoad`. Check the 290-400 range for helpers that only the scorer
  uses. **Keep** `vocabularyKey`, `lemmaKey`, `buildLexemeIndex`,
  `buildCoverage`, `unknownLexemes`, `StudyChip`, `readTimeMinutes`,
  `isPipelineComplete`, `tokenAnchorId`; other files import them.
- **`HoverToken.svelte`**. Remove `pooled`, `underDrag`, the `class:pooled` /
  `class:under-drag` bindings and the `.token.pooled*` CSS. **Keep `staged`**:
  that is the video-practice "add on Begin" staging
  (`routes/practice/video/[setId]`), a different mechanism that happens to share
  vocabulary. `GlossInspector.svelte` uses only `staged`, so it is untouched.
- **`ReaderStudySheet.svelte`**. Remove `poolCount` and the two behaviours it
  drives: pinning the sheet at `>= peek` while the pool is non-empty, and the
  early return that stops it re-retracting. Update the header comment.
- **`readerUi.svelte.ts`** line 40 and **`lib/server/wordActions.ts`** line 10:
  comments mention the pool. `maxBulkSaveTargets` stays because
  `parseSaveWordTargets` / `saveWordTargets` are still used by the video
  practice Begin action; only reword the "Deep 22" comment.
- **`ActionKey.svelte`**: `.sample-pooled` / `.label-pooled` are styling names.
  Check whether the "click · save" row still describes real behaviour before
  touching it (copy decision, not a pool one).
- **`TextProgress.svelte`** line 768: comment only.

## Messages (both `en.json` and `es.json`)

Dead after the change: `studyPoolLabel`, `studyPoolEmptyHint`,
`studyPoolPresetLight`, `studyPoolPresetSteady`, `studyPoolPresetDeep`,
`studyPoolRationaleEdited`, `studyPoolDropToAdd`, `studyPoolReleaseToRemove`,
`studyPoolReplaceEdits`, `studyPoolReplaceYes`, `studyPoolReplaceNo`,
`studyAddWords`, `studyAddWordsBusy`, `studyWordsAdded`, `studyUndo`,
`studyUndoing`, `studyUndoError`, `studyUnknownAddError`,
`studyUnknownAddPartialError`, `studyChipGripLabel`, `studyChipAddLabel`,
`studyChipRemoveLabel`, `studyChipDragHint`.

`studyUnknownAddError` is only used inside `StudyPoolCommit`, so it goes too.
`saveWordErrorGeneric` stays (single-word save).

## Not touched

- Backend, protos, DB. No pool-specific code. `SaveWord` / `RemoveWord` remain.
- Single-word save/unsave from a token or the gloss.
- Video practice staging and its Begin action.
- `docs/text-density-audit.md` and `docs/product-review.md` mention the pool as
  history; leave them.

## Order of work

1. Delete `StudyPoolCommit.svelte`; remove its two mounts.
2. Strip `TextReport.svelte`, then the store and `textReport.ts` helpers it
   used. TypeScript flags anything left dangling.
3. `HoverToken.svelte` and `ReaderStudySheet.svelte`.
4. Remove the `saveWords` action from `wordActions.ts` and the four route files.
5. Delete the dead message keys from both locale files.
6. `npm run check`, then the existing test suite. No test file imports the
   pool helpers today, so coverage is by type-check.

## Verification

Type-check and lint are not enough here; this is UI. In the browser, on
`/thread/[id]` and the mobile sheet (≤700px):

- The study panel shows coverage and the unknown list with no pool, presets,
  commit footer or undo.
- Hovering and clicking a word still saves/unsaves and coverage updates live.
- The mobile sheet no longer refuses to retract when words were staged.
- Video practice still stages words and Begin still saves them.

## If the unknown list goes too

Also remove: `unknownLexemes`, `StudyChip`, `occurrenceIndexes` /
`advanceOccurrence` / `nextOccurrence` in `TextReport.svelte`, the `chip` snippet
and `.chip*` / `.unknown*` CSS, and the keys `studyUnknownLabel`,
`studyUnknownRemaining`, `studyChipOpenLabel`, `studyChipSeenCount`,
`studyChipsMore`, `studyChipsFewer`, `studyNewHereLabel`. Confirm `StudyChip`
has no other importer first (`lib/practice/excerptWords.ts` imports only
`vocabularyKey`).
