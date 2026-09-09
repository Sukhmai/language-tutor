# Product review — Spanish MVP

Reviewed 2026-09-03 against `main` (1af09a0 + working tree). Scope: the
product as an intermediate Spanish learner would meet it, not code quality.
Engineering is not the weak link — the mastery model's monotonicity
guarantees, the pseudoword false-alarm check in the probe, and the
"never ship the answer to the client" discipline in `ReviewCard` are
stronger than most shipped products. Everything below is a product gap.

## Fix first

<!-- 1. **Sync the transcript to the video.** You already have the data. -->
2. **Cap the review debt** (see §7). Bounded sessions, overdue as a ranking
   signal. Deletes the problem that reminders would otherwise have to solve,
   and fixes §6's missing new-card cap with the same mechanism.
3. **Ship one free-composition challenge per session** (see §5). It closes
   §5 without disguising sentence recall as production, and corrects the
   `SkillProduction` mislabeling.


## Words learned from this video

Not a numbered finding — a decided addition, and the only measurement worth
building before there are other users.

Show a per-text retrospective: **"this video taught you 7 words you now
know."** It's the product's claim stated per unit of content — content in,
knowledge out — which makes it a feature a learner actually wants to see, and
the measurement falls out of it for free rather than being instrumented
separately.

**It needs no new data.** `word_contexts.text_id` links every saved word back
to the text it came from; `word_mastery` and `evidence_events` say whether it
subsequently graduated. The join already exists.

**Define "learned" honestly.** Count a word only once it has reached a real
mastery tier through actual review evidence — not the moment it was saved.
Saving is intent; graduating is learning. That distinction is exactly the
discipline §10's `effective_known_words` is missing, and it's what keeps this
number from becoming another inflatable one. (Which tier counts — `familiar`
and up is the natural cut — is a tuning decision, not a design one.)

**Deliberately not now:** attach rate / share-of-content (the denominator is
unobservable until the §1 extension exists and can see what's actually being
watched), probe theta deltas at 8-12 weeks, second-submission rate, cohort
dashboards. All are reasonable later; none are worth building before there is
a second user. Noting them so the omission reads as a choice.

One caveat to carry into whatever measurement comes later: frequency is
explicitly *not* the metric here. Someone watching a Spanish video every other
day is a stronger signal than a daily five-minute streak elsewhere, which means
DAU and 7-day retention windows will misread a healthy user as churned. When
the time comes, measure active weeks out of four.

---

## 1. The "existing habits" wedge is one habit, and the wrong shape

`SubmitURL` is the only ingestion RPC (`proto/text/v1/text.proto:233`),
`ExtractVideoID` accepts only youtube.com/youtu.be
(`backend/internal/youtube/youtube.go:53`), and `/submit` is a single
`<input type="url">`. The pasted-text path CLAUDE.md still describes no
longer exists in the proto.

An intermediate learner's actual Spanish habits are Netflix, podcasts, news
articles, Instagram/TikTok, and books. None work. Even for YouTube the flow
is: watch video → copy URL → open app → paste → wait for the pipeline →
read transcript. That's a *new* habit layered on top, not an improvement to
the existing one.

Cheap fixes, in order of leverage:
- Restore paste-arbitrary-text. The pipeline already handles it; only the
  RPC was removed.
- Article URLs via readability extraction.
- A share-target / browser extension, so submission happens where the habit
  lives instead of requiring a context switch to the app.

### Discussed — why this was cut, and where the line should sit

The cut was deliberate: `SubmitText` was built and removed in `cb86842`
(the same commit that deleted the chat service), to keep the MVP to one
golden path.

The narrowing instinct is right; the line is in the wrong place.

**The loop and the doorway aren't the same thing.** The core loop is
annotate → read with glosses → save → review. Narrowing *there* is real
discipline. Ingestion isn't part of that loop — it's the door into it.
Every source converges on the same `texts` row with the same tokens, and
the reading experience downstream is byte-identical.

**The narrowing didn't save any work.** Pasted text needs the analyzer,
frequency lookup, and translation. YouTube needs all of that plus yt-dlp,
transcript fetch, audio download, R2 storage, waveform precompute,
per-token alignment, and an Anthropic call to re-segment caption soup. The
strict superset got built. The minimal core loop was the thing deleted.

**Two inlets aren't two golden paths.** A golden path is a distinct loop
with its own UI and success state. A URL field and a textarea on one screen
are one path with two doors — and the pipeline already models it that way:
`ProcessingStep` keys are `download | format | analyze | translate`, and
`PROCESSING_STEP_STATUS_SKIPPED` exists precisely so a non-video source can
skip the first two.

**Where the instinct is right.** YouTube-only buys one thing pasted text
never can: native audio, which gates shadowing, per-token timing, and
prosody — the genuine differentiator. If that's the thesis, the boundary
isn't "YouTube vs. everything," it's **material with native audio vs.
without**. That makes podcasts the next expansion and correctly excludes
articles — not off-focus, just unable to do the thing the product is best
at. A much more defensible line, and one a user can understand.

**The cost that actually bites is validation, not market size.** Testing
the core loop needs people using it, and YouTube-only means recruiting
people who already watch Spanish YouTube *and* will change how they do it.
A textarea lets anyone try the loop in ten seconds with whatever Spanish
they have. The door is currently the bottleneck on learning.

**On the "bad input" objection.** Restricting input is a real quality-control
argument — someone pastes a C2 legal contract and the experience is bad.
But per-text coverage against saved vocabulary is already computed: "this
text is 41% known — probably too hard right now" is difficulty gating, which
beats refusing input and is worth having regardless.

**Decision:** restore `SubmitText` behind the same submit screen — one field
that branches on whether the input parses as a URL. Deletion-of-a-deletion,
nothing downstream changes. Keep articles out of the *pitch* if audio is the
thesis; let the textarea exist as the escape hatch that makes the product
testable. Then decide explicitly whether this is "your Spanish listening,
made productive" or "your Spanish input, made productive" — that choice
matters more than which RPCs exist, and §2 is the same bet either way.

## 2. The video and the transcript are two unconnected things on one page

`frontend/src/routes/thread/[id]/+page.svelte:44-64` renders a YouTube
iframe, then `TextProgress` renders the transcript as a static `<p>` below
it. There is no time sync, no follow-along highlight, no click-word-to-seek,
no auto-pause when a word card opens.

This is the biggest miss, because every input already exists:
`AudioWord.start_millis`, `audio_start_token` / `audio_end_token`, and
precomputed `waveform_peaks`. Per-token audio alignment was built and then
used only for shadowing. The core promise — make the video you're already
watching productive — requires the transcript to *be* the player. Right now
it's a wall of text next to one.

Related: there are two playback surfaces for the same content (the YouTube
iframe the user watches, and the R2-hosted yt-dlp audio shadowing uses) with
no way to sync them, because the iframe API isn't wired up.

## 3. Persisting yt-dlp'd audio is a launch blocker

Transcript fetching is defensible. Downloading and storing the audio track in
R2 is against YouTube's ToS, and it's also the most operationally fragile
dependency in the system — see the PO-Token note at
`backend/internal/youtube/youtube.go:9`, and the fact that datacenter IPs get
throttled quickly.

Fine for a personal tool, not fine for a product. It matters because
shadowing, the most differentiated feature, is built entirely on top of it.

## 4. Only vocabulary is modeled — and vocabulary isn't the intermediate plateau

Everything — `word_mastery`, FSRS, the probe, IRT, senses, forecast, the CEFR
bar — is about single words. The B1→B2 wall is subjunctive, ser/estar,
por/para, preterite vs. imperfect, clitics, and se-constructions; plus
listening at native speed; plus collocations.

The signal is extracted and thrown away. Every token carries
`tense`/`mood`/`person`/`number` (`proto/text/v1/text.proto:14-17`),
`MorphologyChip` displays it, and nothing tracks it. There's no "you've read
60 imperfect subjunctives and can't produce one."

A second evidence axis alongside `word_mastery`, keyed on construction rather
than lexeme, is a natural extension — `mastery.Composite` doesn't care what a
"skill" is.

Multiword expressions are structurally invisible: `vocabularyKey()`
(`frontend/src/lib/textReport.ts`) is per-token, so *darse cuenta* and
*a lo mejor* can never be a unit.

## 5. Nothing the learner does is generative

Three review modes: MCQ recognition, type-the-lemma-from-a-translation,
fill-the-blank. Shadowing is mimicry. `frontend/src/lib/AskTakeover.svelte:26-29`
is a `setTimeout` returning a canned string — the tutor doesn't exist. A
learner can max out every number in this app and still be unable to form a
sentence.

The sharpest version: `skillForReviewMode` (`backend/internal/api/vocab.go:750`)
maps `typed_recognition` to `mastery.SkillProduction`, which carries
`DifficultyWeight` **2.0** — double any other skill. With
`typedRecognitionChance = 0.3` fixed across all mastery levels
(`backend/internal/api/vocab.go:40`), that exercise supplies ~30% of reviews
and ~44% of the composite weight.

So the single most influential input to mastery, the CEFR bar, and the
mode-selection feedback loop is typing an isolated Spanish word from an
English gloss. That's L1→L2 lookup, not production, and naming it production
means the model reports a skill the learner has never demonstrated. Sentence
recall was always meant to be recall; the mislabeling is the bug.

### Discussed — what to build instead

**Decision (implemented):** use the Tier 3 free-composition exercise, once
per eligible session. It follows the source-focused movement and precedes the
final transfer movement, so the learner keeps moving while an asynchronous
worker grades the answer. The warm analyzer verifies lemma/form evidence; an
LLM judges meaning, originality, communicative completeness, useful detail,
and successful ambition. The result appears in the recap when ready and is
durable if grading finishes later.

Points reward demonstrated quality rather than raw length: 3 for a correct,
meaningful use, +1 for a useful detail, and +1 for a successfully ambitious
construction. Mastery evidence is separate and receives no credit for a bare
fragment, copied source sentence, or missing communicative task. This makes
the points motivational without letting verbosity or “Yo aprovecho” game the
learning model.

Two facts decide the design:

- `target_form` is in the primary key of `word_mastery`, the unique key of
  `review_cards`, and a column on `evidence_events`. The migration comment
  (`00001_init.sql:418`) calls it "a stable form key for future
  production/conjugation card." It is `''` in every row today. The schema for
  this card already shipped.
- `evidence_events.outcome` is `DOUBLE PRECISION CHECK (outcome BETWEEN 0 AND 1)`,
  but `vocab.go:1401-1403` only ever writes `0.0` or `1.0`. Partial credit is
  already legal and unused.

**The unlock: point the analyzer at learner output.** spaCy only ever sees
native material today. Run it on a learner's sentence and it returns lemma +
POS + full morphology — so production can be graded objectively, feature by
feature, with no LLM in the loop. That changes what's affordable.

#### Tier 1 — form production from real contexts (alternative considered)

The recall card with the prompt inverted:

- **Recall today:** hide the lemma, show the sentence *and* the morphology
  hint (`ReviewContext.pos/tense/mood/person/number`, whose proto comment
  already reasons about why those don't leak the answer). Tests lexical
  retrieval.
- **Form production:** show the lemma, hide the morphology, keep the
  sentence. The learner produces the inflected form.

```
Cuando ___ a casa, ya era tarde.
                                    llegar
```

**Give the lemma, withhold the morphology.** Showing "pretérito, 1sg"
degenerates into a conjugation-table drill. Withholding it is what makes the
card test subjunctive triggers, preterite/imperfect aspect, and ser/estar —
the actual B1→B2 plateau, i.e. §4. Reveal the morphology as a hint after a
miss.

Why it was initially attractive:

- **Grading is objective and free.** The answer is `Token.surface`, already
  stored. Exact match short-circuits through `review.Compare`, which already
  handles accents and typos via the Close→retry path.
- **Near-misses become diagnostics.** On a non-match, send the answer to the
  analyzer and compare features against the target token: same lemma, wrong
  tense → "You used the present; this context needs the preterite." That's
  the natural home for fractional `outcome` — right lemma, wrong form is 0.5,
  not 0.
- **Fast enough for a real session.** One short string through a warm spaCy
  process, only on the miss path. Unlike free composition, forty of these fit
  in a sitting.
- **It fixes the mislabeling.** *This* becomes `SkillProduction` at weight
  2.0; `typed_recognition` demotes to cued recall or its own lighter skill.
- **It collects grammar evidence from day one.** Stash the morphology bundle
  in `evidence_events.metadata` immediately. The cross-lexeme construction
  table (§4 — it needs its own table, since a construction isn't owned by a
  word) can then be backfilled from history rather than started cold.

**Design against card explosion.** `word_mastery` is keyed per word *per
form*, so ten verbs × six tenses × six persons is a lot of cards. Bound the
inventory by real exposure: only mint a form card for a `(lexeme,
feature-bundle)` the learner has actually met in a text — every
`word_contexts` row points at a token position whose morphology is stored.
Finite, and it keeps the "only material you actually read" identity.

Store the feature bundle (`VERB:Past:Ind:1:Sing`) in `target_form`, not the
surface string — it generalizes across lexemes for the later rollup.

#### Tier 2 — reverse translation, graded on lemmas

Show the English gloss of a sentence they've read; they produce the Spanish.
Real sentence-level production, and a card type known to work (Glossika,
Anki production cards).

Many Spanish sentences are correct for one English prompt, so don't
string-compare. Run both through the analyzer and score lemma overlap plus
morphology agreement — that *is* the fractional outcome. Route only genuine
near-misses to Anthropic (already wired in `segmenter_client.go`, no new
dependency) for a yes/no and a one-line correction. Most answers never touch
the LLM.

Retain as a possible later exercise; it can share the analyzer-grading path.

#### Tier 3 — one free composition per session (selected)

"Write a sentence using *aprovechar*." Genuinely generative, but slow and
LLM-graded. Don't make it an FSRS card competing for scheduled slots: make it
one session item drawn from a content word that just came up. Place it before
the final transfer movement rather than at the end, giving the grader time to
finish before the recap. The communicative-task gate and quality rubric above
close the trivial “Yo aprovecho” exploit. One is worth something; forty would
kill the session.

#### Not now

- **LLM-generated novel practice sentences.** Abandons the "real material you
  read" principle, which is the product's identity, and adds generation cost
  per card.
- **Speaking production.** Azure's pronunciation-assessment endpoint is
  *scripted* — it scores against a reference text you supply. Free speech
  needs real STT: new dependency, new failure mode. Shadowing already covers
  articulation; add spoken production once the text path is proven.

## 6. Review-load control is missing, and the schedule leans conservative

- **No daily new-card cap.** `defaultNewLimit = 10`
  (`backend/internal/api/vocab.go:812`) is per *request*;
  `GetNewReviewCards` filters on `phase = 'new'` with no date accounting.
  Reload `/practice` five times and 50 new words are introduced. This is the
  classic Anki death spiral with no brake on it.
- **`GradeEasy` is never assigned.** Recognition passes grade Hard, recall
  passes grade Good (`backend/internal/api/vocab.go:1332`, `:1357`, `:1383`).
  FSRS never sees Easy, so intervals for well-known words grow more slowly
  than the algorithm expects. Combined with the point above, review debt
  compounds.
- **Badge and session disagree.** `CountAvailableReviewCards` is uncapped,
  but a session is capped at 50 due + 10 new. At 200 due the badge says 200
  and the session gives 60 — with no "just do 20" option and no way to
  shorten a session.

## 7. No return trigger at all

No streak, daily goal, reminder, email, or notification. `StudyActions`
polls a due count every 60s while the tab is open
(`frontend/src/lib/StudyActions.svelte:7`) — that's it.

For most habit products this would be the highest-leverage retention lever in
the category. The discussion below reaches a different conclusion for *this*
product: the absence is defensible, but only once the debt that would make a
reminder necessary is removed.

### Discussed — the debt is the problem, not the channel

**Strategy frame.** Target the invested core first, widen later. The initial
question is whether the product creates real value for someone already
motivated — not whether retention mechanics can manufacture usage. That
ordering argues against notifications now, because they'd contaminate exactly
the signal being measured: you'd learn whether people can be nagged back, not
whether they want to come back. Push and email stay available once there's a
population that needs more help; the retention number they'd produce can't be
un-learned.

**Why the channel question was the wrong one.** Lichess and monkeytype are
pure pull because *nothing accumulates* — leave for a month, come back, it's
identical. No debt, so no reminder needed and no guilt on return. Anki is the
opposite, and the "gone four days, 400 cards, quit" burnout is the debt model
working as designed.

This app currently implements Anki's model: `CountAvailableReviewCards` is
uncapped, the forecast folds every overdue card into today, and a session
hands over all 50 due at once. Per §6 it compounds *faster* than Anki's — no
daily new-card cap, and `GradeEasy` is never assigned so intervals grow more
slowly than FSRS expects.

So the reason to want push notifications is the debt. The debt can be deleted
instead.

#### Make the queue debt-free

FSRS stays exactly as-is — it remains the best answer to *which cards matter
most right now*. What changes is presentation:

- A session is **a bounded set** (~20 cards) drawn by priority from the due
  pool, not "everything you owe."
- **Overdue-ness becomes a ranking signal, not a counter.** A card three weeks
  late sorts to the top; it doesn't add to a number that shames anyone.
- **The badge shows session size, or nothing.** `CountAvailableReviewCards`
  returning `247` into that badge is the most Anki-ish object in the UI — the
  guilt mechanic, already shipped.

This doesn't corrupt the model. FSRS handles overdue reviews natively,
recomputing stability from the *actual* elapsed interval; a very late
successful review is more informative than an on-time one. Capping a session
just means some cards wait longer and produce longer-interval data points when
they land.

Same mechanism supplies §6's missing daily new-card cap. One change, two
findings.

Keep `ReviewForecast`, but as something the learner *goes and looks at* — the
lichess stats page: present when wanted, never pushed.

#### The paste is the reminder

The existing habit loop — open YouTube video → paste it in → watch → add words
— fires on its own and needs no notification. The only step without a natural
trigger is *review*. So don't invent a trigger for it; attach it to the one
that already fires.

Submitting a video runs download → format → analyze → translate while
`TextProgress` polls every 2s and `TextProcessingChecklist` shows a progress
list the user is just watching. That's 30 seconds to two minutes of dead time,
in the app, at high intent, inside a reliably-firing habit.

Put the day's cards there: "while this processes — 8 cards." Nearly free (the
practice components already render standalone), and it converts the strongest
existing contextual trigger into the one behavior that lacks one.

The extension / share target from §1 then does double duty: it strengthens the
trigger that already exists rather than adding a new kind.

#### Calendar feed as the only outbound channel

Opt-in, silent, no permission prompt, no nagging — information in a surface
people already trust rather than a prod. It's also the only option that works
today on the phone that hasn't been designed for yet (§8).
`GetReviewForecast(language, timezone, days)` already emits the right shape —
per-day counts, timezone-correct, overdue folded into today — so this is one
handler over an RPC that already ships, plus a per-user token in the URL.

Honest caveats: calendar clients poll on their own schedule (often hours, not
minutes), and "subscribe to a calendar" carries real setup friction. For a
daily practice habit, hour-level precision is fine.

#### On web push, for the record

Web Push on desktop Chrome/Firefox/Edge needs a service worker plus VAPID keys
— **no manifest, no install, no app store**. The PWA-install requirement is iOS
Safari only. Since the product is desktop-only today (§8), push was always
available without any PWA work; the assumed ladder (mobile → PWA →
notifications) is backwards. Noting this so the deferral is a choice, not a
belief that it's expensive.

#### Prerequisite for any outbound channel

There is currently no way to contact any user. `hooks.server.ts:15-22` mints a
guest silently, and `hasAccount` flows exactly one place — `StudySettings`
(`StudyPanel.svelte:18`). Nothing ever asks anyone to sign up.

`users` is `id` + `created_at` only (`00001_init.sql:4-7`): no email, no
timezone, no notification prefs. The address *is* captured — the Google flow
requests the `email` scope (`frontend/src/lib/server/oauth.ts:50,58`) and the
profile blob lands in `credentials.credential_data` — but it's buried in JSONB.
Timezone lives in a browser cookie (`+layout.svelte:50`), which no server-side
job can read.

Even the calendar feed needs an identity. So: add a conversion prompt at a
point of earned value (end of a completed session, or when the first text
finishes analyzing and the coverage bar has something to show), and add
`email`, `timezone`, and `notification_prefs` columns to `users`.

#### The risk being accepted

With no outbound trigger, a user whose contextual loop stops firing — drifts
off Spanish YouTube for three weeks — cannot be recovered. That's real, and
it's being taken deliberately rather than discovered later.

#### Decision

1. **Cap the debt.** Bounded session, overdue as ranking, badge shows session
   size. Also closes §6's new-card cap.
2. **Review in the analysis wait.** Attaches practice to the trigger that
   already fires.
3. **Calendar feed, opt-in**, behind the signup prompt and the three `users`
   columns.

No notifications. Revisit push once there's a wider, less self-motivated
population to serve.

## 8. Mobile is effectively unsupported, and mobile is where the habit is

- Multi-word selection binds `mousedown`/`mouseover`/`mouseup` only
  (`frontend/src/lib/TextProgress.svelte:225-228`) — no pointer or touch
  events. Selection is the entry point to both Shadow and Ask, so both are
  desktop-only.
- `HoverToken` is a hover card; hover doesn't exist on touch.
- The study panel collapses to a 68px icon rail at 1100px and **drops
  `TextReport` entirely** (`frontend/src/lib/StudyPanel.svelte:42`) — so on a
  phone the coverage bar, the chips, and the whole add-pool flow vanish.

People watch Spanish YouTube on phones. The product only works on a laptop.

## 9. No onboarding, and the assessment is buried

A first visit gets a silent guest user (good — `frontend/src/hooks.server.ts:15-22`)
and lands on an empty URL box with a placeholder. Nothing explains what this
is.

Meanwhile the vocab probe — the thing that makes coverage percentages
meaningful for an intermediate learner — sits behind an unlabeled icon in a
rail that collapses. Without it every word in the first text reads
`unknown` and the coverage headline is near-zero garbage. The probe should be
the first run, not a discoverable.

## 10. The vocab dashboard number is inflatable

`effective_known_words` sums `mastery_score` across every saved word,
including probe-seeded rows created from a yes/no self-report. The pseudoword
false-alarm correction is genuinely good defense, but it bounds overclaiming
— it doesn't make a bulk-seeded word equivalent to one the learner has met
and recalled.

`is_assessment_estimate` already tracks the distinction
(`proto/vocab/v1/vocab.proto:40`); the stat doesn't use it. Then
`CEFRMarkers` (`backend/internal/vocab/cefr.go`) turns that sum into a level
claim ("C1 at 8000"), which is the number a user will screenshot and the one
most likely to be wrong.

## 11. Smaller things

- `BuildOptions` dedupes distractors against the target's `Translation` but
  not its `alt_translations` (`backend/internal/vocab/distractors.go:39-47`),
  while `MatchesTranslation` accepts any alt. An MCQ can therefore contain
  two gradeable-correct options.
- `review.Compare` requires byte-exact accents for `Exact`
  (`backend/internal/review/answer.go`). Defensible, but there's no
  "ignore accents" setting, and on a phone keyboard it's pure friction.
- The review forecast's calendar days come from a timezone cookie written
  after hydration (`frontend/src/routes/+layout.svelte:50`), so a user's very
  first forecast is computed in UTC.
- CLAUDE.md is stale in two places: it documents a `SubmitText` RPC that no
  longer exists, and describes translation as Gemini-backed.
