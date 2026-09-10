# Mobile phrase-selection parity — plan

## Goal

The mobile phrase ribbon (in the study sheet) must offer the same actions, with
the same result surfaces, as the desktop `SelectionRibbon`. After the de-drift
work below, both ribbons render the shared `PHRASE_ACTIONS` list, but on mobile
`listen` and `translate` are still dead buttons — they set `selection.action`
and nothing renders. This plan wires those two result surfaces into the sheet.

`shadow` and `ask` already work on mobile: `selection.pick` routes them to the
full-screen `ShadowFocus` / `AskTakeover`, which `TextProgress` mounts
regardless of `mobile.active`.

## Done already (part 3 — de-drift)

- `selection.svelte.ts` now owns `PHRASE_ACTIONS` (the ordered `{id, label}`
  list) and `actionHasCard(action)` (`listen | translate`). Single source of
  truth for both ribbons.
- `SelectionRibbon.svelte` and `GlossInspector.svelte` import that list instead
  of each maintaining their own.
- `'grammar'` removed entirely: `SelectionAction` union, `SelectionActionIcon`
  branch, `selectionActionGrammar` message keys (en + es).

## The one real obstacle: data flow

`SelectionCard` needs `textId`, `tokens`, `sentenceTranslations`, `savedSenses`.
Desktop passes them from `TextProgress` (which holds `currentText`). The sheet's
`GlossInspector` is mounted by `ReaderStudySheet` in the root layout and
currently receives **no props** — for single-word mode it reads
`studyReport.slots` via `readerUi.inspectedToken`.

`studyReport` slots carry `textId`, `tokens`, `savedSenses` but **not**
`sentenceTranslations`.

### Chosen approach: add `sentenceTranslations` to the studyReport slot

1. `textReport.ts` — add `sentenceTranslations: SentenceTranslation[]` to
   `StudySlot` (flows into `SlotData = Omit<StudySlot, 'slotId' | 'seq'>`).
2. `TextProgress.svelte` — include `sentenceTranslations: currentText?.sentenceTranslations ?? []`
   in the existing `studyReport.publish(slotId, { … })` call (~line 238). It is
   already a prop on the component.
3. `GlossInspector.svelte` — in phrase mode, resolve the slot by
   `selection.textId` (not `readerUi.inspectedToken`, which is null for a
   range) and read `tokens` / `savedSenses` / `sentenceTranslations` / `textId`
   from it.

**Alternative rejected:** prop-drill from `ReaderStudySheet` → `GlossInspector`.
`ReaderStudySheet` has no `currentText` either, so it would have to read the
slot anyway — the slot is already the mobile data channel, so widen it once.

## Rendering the card in the sheet

Add an `inSheet` prop to `SelectionCard.svelte` (mirrors `TextReport`'s
`inSheet`): when set, drop the fixed `width: 396px` → `width: 100%`, drop
`box-shadow`, tighten padding to match `GlossInspector`'s `.inspector`
(`11px 12px`, `1px solid var(--sub-color)` border, `var(--bg-color)` bg).

In `GlossInspector.svelte`, phrase branch, below `.phrase-actions`:

```svelte
{#if actionHasCard(selection.action)}
  <SelectionCard inSheet {textId} {tokens} {sentenceTranslations} {savedSenses} />
{/if}
```

**Alternative rejected:** duplicate `SelectionCard`'s ~40 lines of
listen/translate logic into `GlossInspector`. That is exactly the drift we just
removed; one component with a variant flag keeps the translate/listen behaviour
single-sourced.

## Behaviour details

- **Toggle/close:** `selection.pick(id)` already flips `action` back to `null`
  when the active button is re-tapped, so the card closes on re-tap. No new
  logic.
- **Detent:** `ReaderStudySheet` lifts to `half` on `selection.range`. Add an
  effect so opening a card also guarantees `>= half`
  (`if (actionHasCard(selection.action) && detent below half) setDetent('half')`),
  otherwise the card can open below the fold at `peek`.
- **`listen` + video:** `TextProgress` pauses the YouTube player on
  `askOpen || focusOpen`. Extend that guard to also pause when
  `actionHasCard(selection.action)` and `selection.action === 'listen'`, so
  phrase audio and video don't play over each other.
- **`AudioContextPlayer`:** used as-is; it is a fetch + play control with no
  layout assumptions. Verify tap targets are >= 44px in the sheet context.
- **Dismiss:** the phrase `Dismiss` button calls `selection.clear()` which
  resets `action` too — card and ribbon both go away. Unchanged.

## Files touched

| File | Change |
| --- | --- |
| `src/lib/textReport.ts` | `StudySlot.sentenceTranslations` |
| `src/lib/TextProgress.svelte` | publish `sentenceTranslations` into the slot |
| `src/lib/GlossInspector.svelte` | resolve slot by `selection.textId` in phrase mode; render `<SelectionCard inSheet>` behind `actionHasCard` |
| `src/lib/SelectionCard.svelte` | `inSheet` prop → full-width, no shadow, sheet padding |
| `src/lib/ReaderStudySheet.svelte` | detent `>= half` when a card is open |
| `src/lib/TextProgress.svelte` | pause video on phrase `listen` |

No new message keys. No proto/schema changes.

## Verification

- `npm run check`.
- Mobile emulation at <=700px: long-press-drag a phrase → sheet opens with the
  4 actions → tap **Translate** → sentence translation(s) render in the sheet,
  word summary line present → tap **Listen** → audio player renders and plays,
  video pauses → re-tap the active action → card closes → **Dismiss** → ribbon
  and card gone.
- Desktop unchanged: `SelectionRibbon` still shows the card as a floating
  popover (the `inSheet` prop is absent there).
- Cross-check the action set is identical desktop vs. mobile (both iterate
  `PHRASE_ACTIONS`).
