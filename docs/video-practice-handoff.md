# Video practice handoff: entrypoints, rewards, recap

## Context
Excerpt video practice works end to end (`/practice/video/[setId]`), but three things are still weak:
- The thread page only offers a placeholder `section.excerpt-offer` form list (`thread/[id]/+page.svelte:336-382`).
- The runner gives no reward feedback.
- A finished video set has no recap other than the runner's closing manifest. Video sets are not in `SetRail`.

The design handoff (`~/Downloads/design_handoff_video_practice/`: README plus three `.dc.html` mocks) specifies the fixes at high fidelity. Built in three phases (agreed): **A** backend data + recap + SetRail, **B** thread entrypoints, **C** runner rewards. A goes first because B and C link to the recap.

Step 0: copy this plan to `docs/video-practice-handoff.md`, following the in-repo deliverables convention.

**No migration needed.** Everything the design shows can be derived from existing tables:
- `video_practice_sets`, `_items` and `_attempts`.
- `pronunciation_attempts`, reached through `attempts.response->>'shadow_attempt_id'`.
- `evidence_events` (`source='video_practice'`, `source_id` = attempt id, `mastery_after`).

**Approach vs alternative.** Tier movement is derived at read time with the `LAG(mastery_after)` pattern already used by `GetPracticeSets` (`backend/db/queries/practice.sql:173-193`). The alternative was an additive `mastery_before` column on `evidence_events`. It was rejected because it would need a backfill for existing video sets and duplicate state that LAG already gives correctly.

Video handlers use inline SQL through `h.pool`, not sqlc. Stay with that pattern in `video_practice.go`.

---

## Phase A — backend data, recap route, SetRail

### A1. Proto (`proto/practice/v1/practice.proto`), then `buf generate` at repo root
- **`SetSummary`**: add these fields:
  - `token_start`, `token_end`, `start_millis`, `end_millis`
  - `created_at`
  - `correct_count`, `graded_count`
  - `repeated ArcItem items`, where the new message is `ArcItem { section, outcome }` and `outcome` is `correct|wrong|""`
  - `moves_up`, `moves_down`
- **`ListSetsRequest`**: add `text_id` (optional filter), `limit` and `offset` (the rail pages with offset, like `loadMoreSets`).
- **New RPC `GetSetRecap(set_id)`**, returning:
  - Set meta: title, text_id, thread_id, created/completed, duration, excerpt text, translation, token range, millis.
  - Score (`correct/graded`), `moves_up`.
  - `pron_score` and `pron_delta` (vs the user's previous video shadow attempt).
  - `repeated RecapItem`: kind, section, correct, feedback, your answer, correct answer, prompt line, lemma, `user_word_id`, `start_millis` (for the `▶ 1:18` link), `strength_from`/`strength_to`, `pron_score`, production score.
  - `repeated RecapWord`: lemma, gloss, `strength_from`, `strength_to`, `newly_saved`.
  - The next suggested excerpt on that text, for the chain.
  - It does not include due or next-review data.

### A2. Handlers (`backend/internal/api/video_practice.go`)
- **`ListSets`** (`:578`): add the new fields using one aggregate query.
  - Latest attempt per item gives correct/graded counts and outcomes, ordered by position. The section comes from `prompt->>'section'`, with the same kind fallback as the runner's `sectionOf`. Put that fallback in one Go helper next to `planSet`.
  - Moves come from an `ev` CTE: `LAG(mastery_after) OVER (PARTITION BY user_word_id ORDER BY created_at, id)` over all of the user's evidence, filtered to `source='video_practice'` joined through `source_id` → attempt → item → set, then `width_bucket` against `[0.6, 0.75, 0.9]`. This is the same logic as `practice.sql:185-193`.
  - Add the `text_id` filter and limit/offset.
- **`GetSetRecap`**: new handler.
  - Map tiers with the existing `tierName(masteryBucket(...))` helpers used in `practice_hub.go:618-630`.
  - `newly_saved` = the `user_words.created_at` for that word falls within the set's time window.
- Unit-test the pure pieces (section fallback, outcome/score folding) next to `videopractice` tests. Keep SQL in the handler.

### A3. Recap route: `frontend/src/routes/practice/video/[setId]/recap/`
- **`practice/+layout.svelte:19-20` and `+layout.server.ts:21-23`**: bypass the three-column shell only for the runner (`/practice/video/[setId]` exactly), not for `/recap`.
- **`+layout.server.ts`**: load `listSets` for all shell paths, not just `/practice`, so the rail can mix them in.
- **`+page.server.ts`**: calls `getSetRecap`.
- **`+page.svelte`**: rebuilt from the existing `practice/[sessionId]/+page.svelte`. Pull shared pieces into components if they get copied twice (the `.head` shell, the ledger row/detail).
  - **Head**:
    - Eyebrow: triangle marker, title, time and duration, and an `Open at 0:42 ↗` link to `/thread/[threadId]?t=42`. Check that the thread page honours `?t`, and add a `seekTo` on load if it doesn't.
    - Score line with `↑N`, plus the pronunciation mini meter.
  - **Excerpt block**: passage with practiced words underlined in `statusColorVar(tier)`, a `Show translation` toggle, and a compact `AudioContextPlayer`.
  - **Chain**: `SessionArc size="chain" variant="historical"`, then the next excerpt.
  - **Ledger**: no Next column. Result column: `StrengthChip` / pron meter / `4 / 5`. Missed rows are open by default. Detail labels follow the README list.
  - **Words from this excerpt**: `from` chip at 60% opacity, `→`, `to` chip, or `new · saved`.
- **Existing runner manifest**: the markup at `video/[setId]/+page.svelte:705-770` moves here as the ledger's content source. Phase C replaces the closing screen.

### A4. SetRail (`frontend/src/lib/practice/SetRail.svelte`)
- Add a discriminated row: `kind: 'review' | 'video'`. Map video `SetSummary` into it. Merge video rows into `daySections` chronologically by `completedAt || createdAt`.
- **Video marker**: a 7×8 CSS-border triangle in `passageColorVar(textId)`, plus `▶ 0:42` (mono 9px, `color-mix(in srgb, var(--sub-color) 80%, var(--text-color))`).
- Video rows link to `/practice/video/[setId]/recap`, or to the runner if the set is active.
- Arc, `↑N`, accent bar and selection are unchanged.
- **Paging**: extend `?/loadMoreSets` to also page `listSets`.
- Also point the hub's video list links (`practice/+page.svelte:61-75`) at the recap, and move its hardcoded English into `m.*`.

---

## Phase B — thread entrypoints (board 2a)

### B1. Data (`thread/[id]/+page.server.ts`)
- Next to `suggestExcerpts`, call `listSets({ textId })`.
- Build `excerptStates`: the union of suggestions and ranges from completed sets, since suggestions are recomputed on each load and a done range might not reappear.
- Match on exact `tokenStart/tokenEnd`. For each range keep the latest completed set (setId, score, arc items).
- State per excerpt:
  - `done` if it has a completed set.
  - `next` for the first undone excerpt in time order.
  - `later` for the rest.
- Put the pure derivation in `frontend/src/lib/practice/excerpts.ts`, with a vitest file beside it (pattern: `grading.test.ts`).

### B2. Shared state: `frontend/src/lib/excerptState.svelte.ts`
- `StudyPanel` is mounted globally in `+layout.svelte:182` and gets its data through the `studyReport` store. Mirror that design: the thread page publishes `{ threadId, textId, excerpts, selectedIndex, hoveredRange }` to a store, and it clears the store on destroy.
- Alternative: move the card into the thread page. Not used, because the design puts it inside the right-hand panel above `TextReport`.

### B3. Transcript brackets (`frontend/src/lib/TextProgress.svelte` + `lib/segments.ts`)
- Add an `excerpts` prop. Force paragraph breaks at excerpt token boundaries (excerpts are sentence-aligned), then wrap each run of paragraphs in a range with a `.excerpt-group`:
  - Header row: time range, `●` while the playhead is inside, and the state action.
  - Bracket pseudo-element and tint exactly as the README specifies.
- **Actions**:
  - `Practice` + `4 min` is a POST form to the existing `?/startVideoPractice` action.
  - `done` shows a mini `SessionArc` (64px, historical), the score, and a `Recap` link.
- The `hoveredRange` from the store adds the hover tint.
- Add a `▯ 2 excerpts · 1/2 ↓` link under the `<h1>` that scrolls to the next undone group.
- Delete `section.excerpt-offer` and its CSS. Keep the processing and empty-state messages.
- Alternative: an absolutely positioned overlay measured from token rects. Rejected because the header row needs real layout space and it breaks on resize/reflow.

### B4. Study panel card: new `frontend/src/lib/ExcerptCard.svelte`
- Rendered at the top of `StudyPanel`, above `TextReport`, when the store is populated.
- **Rows**: time, status, a 2-line italic opening, and `SessionArc size="rail"` (`preview` variant, or `historical` once done).
- **Selected row styling**: bg `--bg-color`, border `--main-color`.
- **Start button**: full-width `START EXCERPT N` with a `↵` kbd. It is a form posting to `/thread/[id]?/startVideoPractice`.
- **↵ handling**: bind Enter only when there's no selection, no takeover is open, and focus isn't in a field. Check it doesn't conflict with ActionKey.
- **More**: `N more ⌄` expands the alternatives.
- **Hover**: row hover writes `hoveredRange`.
- **`TextReport`**: gains a `collapseCoverage` prop, and the legend is collapsed by default on video threads.
- **Mobile**: `ReaderStudySheet` renders `ExcerptCard` first in its `peek` snippet.

### B5. Strip under the video (`thread/[id]/+page.svelte`)
- **Watch tracking**: in `startPolling` (`:125-141`), accumulate watched ms per excerpt. Only count forward deltas under 1s while the playhead is inside the range, so seeks don't count.
- **Trigger**: on crossing `endMillis` with ≥70% watched, show the strip for that excerpt.
  - At most once per excerpt per page load.
  - Suppressed while `selection.askOpen || selection.focusOpen`.
- **Placement**: a new `ExcerptStrip.svelte`, positioned absolutely at `top:100%` inside `.video-frame`. z-index 6. Entrance is 420ms `cubic-bezier(.32,.72,0,1)`.
- **Timer**: a 12s bar. It does not pause the video.
- **Dismiss**: the × button or the timeout collapses the strip to a `▶ 1 ready` pill (top-right of the frame). Clicking the pill scrolls to the bracket.

---

## Phase C — runner rewards (`practice/video/[setId]/+page.svelte`)

### C1. Helpers
- `frontend/src/lib/practice/rewardSound.ts`: the `tone()` synth, with `sfxCorrect(combo)`, `sfxWrong`, `sfxSection`, `sfxTick(i)` and `sfxComplete`. It is a port of the mock (`Video Practice Runner.dc.html:304-317`).
  - The `AudioContext` is created lazily on the first user gesture (the first answer/click).
  - Every call is a no-op when sound is off or `AudioContext` is missing.
- `frontend/src/lib/practice/soundPref.ts`: localStorage read/write with a `browser` guard and try/catch, copying `actionKeyPref.ts`.
- Intensity is fixed at `moderate` as a module constant. The design's tweak isn't user-facing.

### C2. Correct/wrong feedback
Hook into `submit()`'s verdict branches (`:274-284`).
- **Answered element**: a Svelte action `use:reward` applies the pop scale plus a `--label-number` ring to the option, blank or line element on a correct answer, and a 340ms shake on a wrong one.
- **Option colours**: per the README (`color-mix` 9% / 7%).
- **`.outcome-pill`**: gets a `✓` prefix and the back-out entrance.
- **Header arc**: `SessionArc` gets an optional `pulseIndex` prop for the 520ms scaleY + glow.
- **Streak**: the number animates `1.5→1` and its colour animates. The newest `.bar` grows from the bottom; replace the infinite `pulse`.
- **Sound toggle**: an on/off control goes in `.session-stats`, right-aligned.
- **Reduced motion**: add a local `@media (prefers-reduced-motion: reduce)` rule that drops transforms but keeps the colour state. The global `app.css:194` rule already zeroes durations.

### C3. Section interstitial
- When `advance()` crosses a section boundary, set `interstitial = { section, correct, total }` and render the stage:
  - The eyebrow and a Fraunces 56px score.
  - Segments filling with a 110ms stagger.
  - A 160px timer bar.
  - `Focus ↵`, which auto-continues after 1.9s. Click or Enter skips it.
- Play `sfxSection()`.

### C4. Set complete
- Replace the manifest (`:705-770`) with the new screen:
  - Header: `SET COMPLETE` and the excerpt/time range.
  - Score: Fraunces 72px, counting up while the `chain` arc lights segments in turn (`sfxTick(i)`), then `sfxComplete()`.
  - `↑N`.
  - Stats row: best streak (tracked locally as the max of `combo`), `Pronunciation 86 ↑4`, and `Words moved`.
  - `Hear it again` with `AudioContextPlayer`.
  - Buttons: `See recap →` and `Back to video`.
- `+page.server.ts` also loads `getSetRecap` when `status === 'completed'`, for moves, pron and delta.

All new copy goes through paraglide (`frontend/messages/en.json`, `es.json`). Keep it terse, per the handoff.

---

## Critical files
- `proto/practice/v1/practice.proto`, `backend/internal/api/video_practice.go`
- `frontend/src/routes/practice/{+layout.svelte,+layout.server.ts,+page.svelte,+page.server.ts}`, plus the new `practice/video/[setId]/recap/`
- `frontend/src/lib/practice/SetRail.svelte`, `frontend/src/lib/SessionArc.svelte`
- `frontend/src/routes/thread/[id]/{+page.server.ts,+page.svelte}`, `frontend/src/lib/{TextProgress.svelte,segments.ts,StudyPanel.svelte,TextReport.svelte,ReaderStudySheet.svelte}`
- New files: `lib/excerptState.svelte.ts`, `lib/ExcerptCard.svelte`, `lib/ExcerptStrip.svelte`, `lib/practice/{excerpts.ts,rewardSound.ts,soundPref.ts}`
- `frontend/src/routes/practice/video/[setId]/{+page.svelte,+page.server.ts}`

## Verification
- **Backend**:
  - `buf generate` (root)
  - `go build ./... && go test ./internal/...` (`backend/`)
  - New tests for section fallback and outcome folding.
- **Frontend**:
  - `npm run check`
  - `npx vitest run` (covers `excerpts.ts`)
- **Browser** (the dev servers auto-reload, so no restarts), via claude-in-chrome, in both themes, at desktop width and at ≤700px:
  - **Phase A**: open `/practice`. Video sets are interleaved in the rail with triangle markers. Open a completed set's recap and check the head, ledger (no Next column) and words chips. Check that `Open at` seeks the thread.
  - **Phase B**: open a YouTube thread.
    - Brackets show the next/later/done states.
    - Hovering a card row tints the matching range.
    - Pressing ↵ starts a set.
    - Playing through an excerpt shows the strip once, auto-dismisses it to the pill after 12s, and the pill scrolls to the bracket.
    - Opening Ask suppresses the strip.
    - On mobile, the card appears in the sheet's peek.
  - **Phase C**:
    - Run a set: correct/wrong animations and sounds fire.
    - The sound toggle persists across a reload.
    - The section interstitial auto-continues.
    - The set-complete sequence ends in `See recap →`.
    - With reduced motion enabled in DevTools, the transforms are skipped and the colours remain.

---

## Implementation status (2026-09-24)

All three phases are built. `go test ./...`, vitest (65 tests) and `svelte-check` (0 errors) all pass.
- **Server-rendered (checked against dev data):** recap page, rail video rows, thread brackets (next / done / later), and the runner's set-complete screen.
- **Not browser-verified yet:** anything client-side. That covers the panel card, which is published from an effect, the strip trigger, the ↵ shortcuts, animations and sound, and mobile layouts.

Where the build deviates from the design, and why:
- **Recap "Excerpt N":** the header reads `Excerpt · 0:42–1:31`. An excerpt number isn't stable, because suggestions are recomputed on each load.
- **"Answered in" row:** omitted. Video attempts don't store latency.
- **"Correction" row:** omitted for Production. Video `use` grading stores feedback and points, not a correction.
- **Intensity:** fixed at `moderate`, so there are no `playful` sparks and no `subtle` rule sweep.
- **Sound toggle on phones:** stays in the footer, where the other stats are hidden at ≤700px.
- **Tier moves:** derived at read time (`loadWordMoves`, the LAG pattern). A word with no earlier evidence starts at `new`, the same as the review recap, so the first video evidence on a probed word can read `new → known`.
- **SessionArc:** segments now carry `data-seg` (the item index). The runner animates them directly; there is no `pulseIndex` prop.
