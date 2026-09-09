# Text-density audit — frontend

Worst offenders where labels / restated information could be carried by a
symbol, position, or the surrounding context. Ranked roughly worst-first.
Add corrections inline under each item.

---

## 1. `vocab/+page.svelte` — the dashboard header stack  ✅ DONE

One number ("effective words") is explained four times on one screen:

- `level-card` eyebrow: **"Estimated level"**
- `effective-count`: big number + **"Effective Vocab"**
- `level-track` … `progress-summary`: **"Progress to B1"** + `%`
- `progress-note` (`progressNote`)
- `method-note`: `↳` **"Mastery-weighted words count partially while you are still learning them."**
- then `mastery-card` repeats it: eyebrow **"Effective vocabulary over time"** *and*
  h2 **"Effective vocabulary history"** (near-duplicate, stacked), plus
  `mastery-method` **"The same mastery-weighted word total used in your level estimate."**

"Effective vocab / effective words / Effective vocabulary" appears ~5× on one page.
The two method notes say the same thing in different words.

**Correction applied:** trend card header collapsed from eyebrow
+ h2 (both "Effective vocabulary …") to one eyebrow = `vocabEffectiveWordsLabel`
("Effective Vocab"); endpoint readout dropped its "Effective Vocab" label,
keeps the month only; `vocabMasteryTrendMethod` note deleted (weighting is
still explained once, in the level-card `method-note`). Removed dead keys
`vocabMasteryTrendLabel`, `vocabMasteryHistoryTitle`, `vocabMasteryTrendMethod`
from both locales.

---

## 2. `TextReport.svelte` — coverage section labels itself 3 ways

- eyebrow toggle **"This text"** (panel is already the study panel for this text)
- headline `72%` + caption **"known to you"** (filler under a % on a coverage panel)
- disclosure `legend`: tier name + count per row
- `counts` strip: `Words` / `Unique` / `Read time`, each value + uppercase label

`studyWordsLabel` "Words" and `studyUniqueLabel` "Unique" only make sense as a
pair — `142 words · 88 unique · 6 min` is one line, no stacked labels.

**Correction:**

---

## 3. `TextReport.svelte` — the pool has 4+ instructional strings

- `studyPoolLabel` **"Add pool · {count}"**
- presets **"Light 12 / Steady 20 / Deep 30"**
- `studyPoolRationale` full sentence: *"The 20 that pay off most here: each
  appears at least twice and is common enough in Spanish to meet again."*
- `studyPoolEmptyHint` **"Pick a size, or drag words in from below."**
- `studyChipDragHint` **"tap → jump · ⠿ → drag"**
- `studyUnknownRemaining` **"Unknown · {count} left"** + a separate `.drag-hint`

The drag affordance is explained in prose in two places; the rationale
sentence restates what the preset name already implies.

**Correction:**

---

## 4. `ActionKey.svelte` — a whole component that is restated text

Title **"Key"**, toggle **"What can I do here?"**, then:

- rows: sample + **"hover · meaning"**, **"click · save"**, **"drag · actions"**, **"play from here"**
- `marks`: **"Your marks"** + 5 rows, each a "saved" sample + tier name, to
  explain one underline that fades with mastery

The 5-row tier key is the heaviest part — five labeled rows for a single
visual treatment whose whole point is that it's a gradient.

**Correction:**

---

## 5. `TextProgress` / `TextReport` processing row — "Processing" twice

`studyProcessingSteps` **"Processing · {done} of {total}"** sits next to
`processingInProgress` **"Processing…"** in the same row. Step names are full
sentences: "Transcribe and separate speakers", "Translate ambiguous words",
"Reformat transcript", "Download transcript".

**Correction:**

---

## 6. `WordPanel.svelte` — "This word" ×2 + labeled number + count row

- `aside aria-label` **"This word"** *and* section eyebrow **"This word"**
- headline: `0.62` + caption **"mastery · Familiar"** — "mastery" duplicates
  the bar directly below it; tier name duplicates the `StrengthChip`
- `counts`: `12` **Reviews** / `80%` **Correct** / `3` **Contexts** — three
  stacked value+label pairs ("Correct" for a bare % is also ambiguous)
- `review-footer`: **"Next · {date}"** + review-type word

**Correction:**

---

## 7. `HoverToken` / `GlossInspector` eyebrow — "in this text"

`glossOccurrences` = **"{count}× in this text"**. The card is anchored to a
word *in the text* — `4×` alone (or `4×` with a jump affordance) carries it.

**Correction:**

---

## 8. `practice/session/+page@.svelte` — three counters + five-part prompt + labeled footer

- counters: top **"{n} / {total}"**, `section-count` **"{n} / {len}"**,
  (and `practiceProgressLabel` "Card {current} of {total}" in messages)
- production task: `practiceProductionPrompt` "Use this word in your own
  sentence" + `practiceProductionGuidance` "Add a detail that makes the
  meaning clear." + `practiceProductionStretch` "Optional +1: connect two
  ideas or try a challenging tense or mood." + `practiceProductionAnswerLabel`
  "Your original sentence" + placeholder "Write a sentence…" — 5 strings for
  one textarea
- footer stats: **"Streak {n}"**, **"Accuracy {n}%"**, **"Pace {s}s / word"**,
  **"Passages {n}"** — label+value inline, always on
- always-visible key hints: `practiceKeyHint`, `practiceProductionKeyHint`

**Correction:**

---

## 9. `assessment/+page.svelte` recap — paragraph-length notes

`assessmentRecapNote`, `assessmentRecapLowConfidenceNote` are full
explanatory paragraphs; `assessmentRecapRangeNote` "Likely between {low}
and {high} words" restates the estimate shown above it.

**Correction:**

---

## Smaller instances

- `submit/+page` — `newTextLabel` / `newTextEyebrow` / `newEntryLabel` all
  = "New Input" (same string, 3 keys, rendered near each other)
- `StudyActions` — icon actions carry both `title` and `aria-label` (this
  one is deliberate a11y, not visible bloat — noted so it isn't "fixed")
- `ReviewForecast` — `vocabForecastTodayRemainingLabel` "reviews left
  today" + aria duplicate; legend has both "Strength" and "Review type"
  labels over small swatch rows
