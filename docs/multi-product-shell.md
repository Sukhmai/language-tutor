# Many products, one learner: navigation and learner state

Status: design discussion, v2 (2026-11-17). No code written. This designs the
end state from scratch; keeping today's app working step by step is not a
constraint.

The backend half is already designed (`docs/learner-state-platform.md`):
every product writes evidence through `learner.Record` with its own `source`.
This doc is the UX half: how a learner moves between products, where settings
live, and how their learner state follows them.

## Decisions so far

- `/` is the product launcher. The reader moves to `/read`.
- The reader is one product among several, not the default.
- The learner hub is `/me`.
- The `/practice` hub goes away. Video practice is entered from the reader;
  past sessions are found in `/me`.

## What today's layout gets wrong for a hub

Global concerns are stored inside product chrome:

- **Nav** (`AppNav`: Read / Vocab / Practice) is rendered at the top of each
  area's *right panel* (`StudyPanel`, `PracticePanel`, `WordPanel`) on
  desktop, and as a bottom tab bar on mobile.
- **Settings** (`StudySettings`: theme, feedback, interface/native language,
  sign-in) are the footer of the same three right panels, copied into each.
- **Language** is decided in several places: the active course, `?lang=`,
  and Storm's own cookie.

That works when there are three tabs of one app. With N products it means
every product must host a right panel just to carry the nav and settings, and
a product without one (Storm, the video runner) has no way back except a
hard-coded Exit link.

The **rail** is a different matter. It isn't global chrome; it's the reader's
library (texts grouped by language). That's a good design *for the reader*,
and it should stay there. `/me` may want a list rail of its own (words). Storm
should have none.

## Three layers of chrome

The core of the redesign is to separate what belongs to the learner from what
belongs to a product.

| layer | belongs to | contents | where |
|---|---|---|---|
| **Dock** | the learner | home, product switcher, language, "Me" | one persistent element, the same in every product |
| **Product chrome** | a product | its rail, panels, its own settings (sound, transcript mode, action key) | wherever the product wants |
| **Overlays** | the learner | item sheet (word), session delta, account prompt, toasts | above any product |

A product renders its content and its own chrome, and reserves one slot for
the dock. Nothing global lives in a product's panel.

### The dock

A small cluster, not a full top bar, because the main products are
immersive (Storm, the video runner, the reader's full-height columns) and a
bar would take height from all of them.

```
desktop, top-right of every product:          mobile, right side of the top bar:

   ┌──────────────────────────────┐              ┌───────────────────────┐
   │  ES ▾    ⌗    ◐ 1,284  (+12)  │              │ ≡ Title     ES  ⌗  ◐ │
   └──────────────────────────────┘              └───────────────────────┘
    language  products  Me
```

- **Language chip** (`ES ▾`). See [Language](#language).
- **Product switcher** (`⌗`). A popover grid of products, each card showing
  its slice of learner state ("Storm · best 34 today", "Read · continue
  *El viaje*"). Picking a product returns to *where you last were in it*, not
  to its root (per-product `returnTo`, which already exists for the reader).
  The brand mark next to it goes to `/`.
- **Me** (`◐ 1,284`). Your word count, with a ring for level. When evidence
  lands it animates a delta (`+12`, "3 up a tier"). Tapping it opens the
  **session sheet** (below); a second tap or "Open Me" goes to `/me`.
  Account, sign-in and global settings live under Me.

Mid-run in Storm and in the video runner, the dock collapses to an Exit
control. Intros and recaps show it in full.

**Why not a bottom tab bar on mobile?** Tabs imply a small, fixed set of
destinations and permanently take ~56 px from every product, including
the ones that need the full screen. A switcher scales to any number of
products and is out of the way.

**Why not a left global rail (Slack/Discord style)?** It competes with the
reader's own rail on desktop (two rails side by side) and doesn't work on
mobile at all.

### Settings: split by owner

- **Global, under Me → Settings**: interface language, native language,
  theme, sign-in methods, Anki import/export, feedback. One copy, at
  `/me/settings`, also reachable as a menu from the Me button.
- **Product, inside the product**: Storm's sound toggle; the reader's
  transcript mode, action-key preference, study settings. They stay where
  the learner uses them.

`StudySettings` stops being copied into three panels.

## Learner state across products

The learner should feel their state at three depths, from glance to full
view, without leaving the product they're in.

### 1. Ambient: the Me button

Always visible. It answers "is this doing anything for me?" by showing the
`+N` after any write. The trigger is simple: a product action that writes
evidence returns a small delta (words touched, tier changes), and the dock
shows it. The backend already returns before/after composite from
`learner.Record`, so this is a matter of passing it through.

### 2. Peek: sheets, opened with shallow routing

Sheets open over the current product with SvelteKit shallow routing
(`pushState` + `page.state`). The URL stays the product's, Back closes the
sheet, and a reload or deep link falls back to the full `/me` page. This is
what fixes the Storm recap problem in general: no product ever has to
navigate away to show learner state.

- **Session sheet** (from the Me button): what this session did, such as
  "Word Storm · 34 words · 3 promoted", with each word tappable.
- **Item sheet** (from any word anywhere): mastery, tier, meanings, history
  labelled by product ("Word Storm", "Video practice", "Reading").

On desktop the sheet is a right-side drawer; on mobile it's the existing
`BottomSheet`.

**Is a word sheet right for every product?** Mostly, with two refinements:

- **Make it an *item* sheet, not a word sheet.** The writing product will
  produce grammar evidence (Phase 2's `learner_observations`, keyed by a
  rule or grammar point), not word evidence. The sheet should take a
  learner item (`word:<id>`, later `grammar:<key>`, `phrase:<id>`) so every
  product opens the same overlay for whatever it taught.
- **The reader keeps its own inline inspector.** Hovering a token in the reader
  already shows rich word information in context (`StudyPanel`, the
  token inspector), and a drawer would be a step backwards there. The
  reader's inspector gets an "Open in Me" link that opens the item sheet. The
  sheet is for products that have no word surface of their own: Storm's
  recap, video recaps, the writing product, the launcher, `/me`'s activity
  feed.
- **Not mid-task.** Storm mid-run and the video runner don't open sheets;
  their words become tappable on the recap.

### 3. Full: `/me`

`/me` is a destination, not a modal:

- **Activity**: sessions across products, newest first, grouped by
  `(source, source_id)`, each linking to that product's recap URL. This
  replaces the practice hub's history rail and is the "go back to that
  product" path.
- **Words**: today's `/vocab` list and detail (`/me/words/[id]`).
- **Level and progress**: tier counts and a level estimate, per language.
- **Settings**: see above.

### What products owe this system

1. Register in `lib/products.ts`: id, name, icon, href, the evidence `sources`
   it writes, the languages it supports, and `recapHref(sourceId)`.
2. Every session ends at a recap with its own URL, keyed by the same id it
   passes as `SourceID` to `learner.Record`. That id is how `/me` links back.
3. Return the evidence delta from any write so the Me button can show it.
4. Render learner items with the shared component (`VocabWord` today), which
   opens the item sheet.
5. Leave a slot for the dock; put no nav or global settings in product chrome.
6. Work for an anonymous visitor (a guest is created on first write, as today).

## Language

Language is learner context, like the active account in a multi-account app,
so it lives in the dock, not in each product.

- **The chip shows the active language** (`CourseMark` + code). Tapping it opens
  a small list of the learner's languages with a word count each, plus
  "Add a language". Picking one switches immediately: no page change, the
  current product reloads its data for that language.
- **There's one active language everywhere.** Storm's separate cookie and
  `?lang=` handling collapse into it. A marketing link `/storm?lang=fr` sets
  the active language, and so does picking a language on Storm's intro.
- **Products declare what they support.** If the active language isn't
  supported, the product says so on its own start screen and offers the
  nearest switch, rather than silently using another language. The launcher
  dims products that don't support it.
- **Possible shortcut**: a keyboard chord (e.g. `L`) that cycles languages, for
  someone who studies two at once. It's cheap to add once the chip exists.
- **`/me` filters by language** and defaults to the active one, but can show
  all.

The one exception is the reader's rail, which groups texts by language today.
It can keep showing every language (it's a library), with the active one
expanded.

## The launcher (`/`)

The launcher is the learner's home, not a marketing page. Products are
marketed at their own URLs.

```
┌──────────────────────────────────────────────────────────┐
│ amari                                  ES ▾   ⌗   ◐ 1,284 │
│                                                          │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐       │
│  │ Read        │  │ Word Storm  │  │ Write       │       │
│  │ continue    │  │ best 34     │  │ soon        │       │
│  │ El viaje →  │  │ today       │  │             │       │
│  └─────────────┘  └─────────────┘  └─────────────┘       │
│                                                          │
│  This week   ▁▃▅▂▆  212 words practised · 9 up a tier    │
│  Recent      Storm run · 34   Video set · El viaje  …    │
└──────────────────────────────────────────────────────────┘
```

Each card shows that product's slice of learner state and a resume action.
Below the cards is a compact version of `/me`'s activity. An anonymous
visitor sees the same cards with a language picker in place of the stats.

## Routes, end state

```
/                       launcher
/read, /read/[threadId] reader (rail + panels), video practice entered from here
/read/practice/[setId]  video runner; …/recap is its recap
/storm                  Storm intro/run; /storm/runs/[runId] recap
/write …                future grammar product
/me                     activity
/me/words, /me/words/[id]
/me/settings
```

The root layout holds only: auth/session, analytics, the dock, the sheet host,
the account prompt and toasts. Each product is a route group with its own
layout.

## Backend needs

- `GetStormRun(run_id)` for the recap URL. Do it alongside moving Storm
  into `storm.v1.StormService`, which is already planned.
- Every evidence-writing RPC returns a `LearnerDelta` (words touched, tier
  changes, composite before/after).
- `learner.v1.LearnerService`:
  - `ListActivity(language, cursor)`: evidence grouped by
    `(source, source_id)`, for `/me` and the launcher.
  - `GetLearnerProfile(language)`: counts, level and the Me button's numbers.
  - `GetItem(item_ref)`: the item sheet. Today it wraps `GetWordDetail`.
- A per-learner active language that every product reads. The course
  service already holds an active course, so check that it covers this.

## Open questions

1. **The dock's position on desktop.** Top-right floats over every product,
   which is the simplest contract. The alternative is the top of each
   product's own header, which looks more integrated but is a slot every
   product must lay out.
2. **What the Me button shows.** Word count is concrete; a level or ring is
   more motivating but needs a level estimate (Storm's level is per device,
   so it would need moving server-side).
3. **Video practice's entry points.** If the practice hub goes, the reader
   must surface "practise this excerpt" well. The excerpt cards and the
   Practice action already do this. `/me` could add "practise weak words",
   which picks a set across texts.
