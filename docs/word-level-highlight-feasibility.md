# Word-level video highlighting: feasibility

Date: 2026-10-13. Data: dev DB, all `text_audio_tracks` (35,375 timed words).

## Verdict

Feasible, and mostly a frontend change. The data is good enough and already
reaches the client. The one real blocker is the 250 ms poll in
`ThreadReader.svelte`, which is too coarse for words.

## Current state

- `ThreadReader.svelte` polls `player.getCurrentTime()` every 250 ms into
  `currentTimeMillis` (`startPolling`).
- `/api/text/[id]/timing` already returns whole-text per-token
  `{position, startMillis, endMillis}`, loaded into `tokenTimings`.
- `TextProgress.svelte` reduces that to a per-paragraph seek time
  (`paragraphSeekMillis`) and picks `activeParagraphIndex`. Word timings are
  fetched and then discarded down to one number per paragraph.
- Each token renders as a `HoverToken` carrying `data-token-position`.

## Findings from dev data

| Metric | Result | Implication |
| --- | --- | --- |
| Non-punctuation tokens with timing | ~100% (the 85% overall is all `PUNCT`, which has no acoustic span) | No coverage gaps among words |
| Start times non-monotonic | 0 of 35,375 | Safe to binary-search by start |
| Overlap with previous word | 15 (8 over 50 ms) | Negligible |
| Mean confidence | 0.95-0.99 per track; 1,162 words (3%) under 0.8 | Fine |
| Duration percentiles (5/25/50/75/95) | 60 / 144 / 260 / 480 / 825 ms | Words are short |
| Words under 80 ms | 3,210 (9%) | Brief flashes; mostly function words |
| Zero-duration words | 116 (0.3%) | Handle with a minimum hold |
| Pause after word over 300 ms | 13% | Sentence/phrase breaks |
| Gap over 1 s | 600 | Music/silence/untranscribed stretches |

Spot check of one track reads as plausible, contiguous speech
(`De[221338-221453] dónde[221453-221667] sale[221699-221913] ...`).

I could not verify absolute accuracy (is the highlight on the word you hear?)
from the DB alone. This analysis shows internal consistency, not ground truth.
That needs a listen test.

### The poll rate problem

Simulated against the real timings, the expected share of words that never
get a poll tick while "current":

| Update rate | Words skipped |
| --- | --- |
| 250 ms (today) | ~17% |
| 100 ms | ~4% |
| rAF (~60 Hz) | ~0.04% |

40% of words last under 250 ms. At the current rate the highlight would visibly
jump over words. Paragraph highlighting hides this entirely.

## Recommended design

1. **Faster clock.** Keep the 250 ms poll as the truth source for
   watch-time/milestones. For highlighting, run a `requestAnimationFrame`
   loop while playing that extrapolates:
   `now = lastPolledMs + (performance.now() - lastPolledAt) * playbackRate`,
   resynced on each poll and on `onStateChange`/seek. Alternative: just poll
   at 100 ms. Cheaper and simpler, but still skips ~4% of words and looks steppy.
2. **Lookup.** Build a sorted array of `{position, start, end}` from
   `tokenTimings` once; binary search for the last word with
   `start <= now`. Use "last started" rather than `start <= now < end`, so
   the highlight does not flicker off in the 13% of inter-word pauses, and
   clear it after a long gap (say end + 600 ms) so silence does not leave a
   stale word lit.
3. **Apply imperatively, not through Svelte state.** Toggle one class on the
   `[data-token-position]` element (remove from previous, add to next). Do
   not thread the active position into each of hundreds of `HoverToken`s as a
   prop at 60 Hz. Needs a name that does not collide with `HoverToken`'s
   existing `.active` (hover) class, e.g. `.speaking`.
4. **Keep the paragraph highlight** as the coarse layer: it still drives
   auto-scroll and the seek gutter. Word highlight sits on top; paragraph
   logic is unchanged.
5. **Style** must coexist with `.in-selection`, `.inspected`, `.staged`,
   `.fixed`. Use a background/underline tint, not a color change, and respect
   `prefers-reduced-motion` (no transitions).

Rough effort: ~1 day. Touches `ThreadReader.svelte` (clock),
`TextProgress.svelte` (lookup + class toggle), `HoverToken.svelte` (CSS only).
No backend, proto, or migration changes. Share and welcome pages reuse the
same components and timing route, so they get it for free.

## Risks / unknowns

- **YouTube clock latency.** `getCurrentTime()` is not frame-accurate and the
  iframe lags the audio by roughly 100-300 ms depending on buffering. Likely
  fine for reading-along, but a constant lead offset (~100-150 ms) may be
  needed. Needs on-device tuning.
- **Alignment accuracy unverified** (see above). Check ~5 clips by ear before
  committing. Compare against `audio_transcript_words` (raw ASR) for any track
  that looks off.
- **Rapid-speech passages**: the 9% of words under 80 ms will flash. Option:
  enforce a ~120 ms minimum visible hold, but this makes two consecutive
  short words overlap their highlight.
- **Mobile**: the reader uses a bottom sheet/drawer (`mobile.svelte.ts`);
  per-frame class toggling is cheap, but check the sheet's scroll-follow
  does not fight word-level updates (keep scroll keyed on paragraph, not word).
- **Untimed words (~0.1%)** simply never light up; acceptable.

## Alternatives considered

- **Bind active position into `HoverToken` via props/context.** Simplest
  to write, but re-renders every token at the update rate. Rejected for cost.
- **Karaoke-style per-word progress fill (using `end - start`).** Nicer, but
  the 9% sub-80 ms words and the clock jitter make a smooth fill look worse
  than a discrete highlight. Defer.
- **Sentence-level highlight.** Needs no clock changes (sentences last
  seconds, fine at 250 ms) and is a cheap intermediate step if word-level
  tuning drags. Worth it only if the listen test shows alignment is shaky.
