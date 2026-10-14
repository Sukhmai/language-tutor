# PostHog setup and dashboards

This guide is the operational counterpart to the analytics rules in
`AGENTS.md`. Event names and property meanings are product contracts; update
this file when instrumentation changes.

## 1. Connect the app

1. Create one PostHog project and choose the US or EU region.
2. Copy its **project token** (not a personal API key).
3. Set these variables to the same project and ingestion region:

   ```dotenv
   # frontend
   PUBLIC_POSTHOG_PROJECT_TOKEN=phc_...
   PUBLIC_POSTHOG_HOST=https://us.i.posthog.com
   POSTHOG_PROJECT_TOKEN=phc_...
   POSTHOG_HOST=https://us.i.posthog.com

   # Go API and worker
   POSTHOG_PROJECT_TOKEN=phc_...
   POSTHOG_HOST=https://us.i.posthog.com
   ```

   For EU, use `https://eu.i.posthog.com` everywhere.

4. Deploy/restart the frontend, API, and worker.
5. In **Activity → Live events**, visit the app as a new guest, submit a video,
   and confirm `$pageview`, `guest created`, and `video submitted` share the
   same distinct ID.
6. Confirm a replay contains layout and pointer movement but masks every text
   node and input. Do not relax the masking globally.
7. Add internal/test users to a PostHog cohort and exclude that cohort from all
   production dashboards.

No token means analytics is disabled; local development needs no special mock.

## 2. Create reusable actions

In **Data management → Actions**, create these actions before the dashboards:

### Meaningful learning activity

Match any of:

- `word saved`
- `review answered`
- `practice session completed`
- `vocabulary assessment completed`
- `pronunciation attempt completed`
- `production attempt submitted`
- `video watch time recorded` where `watch_seconds >= 10`

This action defines a learning-active user. Do not use page views for learning
DAU, retention, or activation.

### First value reached

Match any of:

- `word saved`
- `review answered`
- `pronunciation attempt completed`
- `video watch milestone reached` where `milestone_percent >= 25`

### Content ready

Match `video processing completed`.

### Content failed

Match either `video submission failed` or `video processing failed`. For core
pipeline reliability, filter worker failures to stages `text:fetch_transcript`,
`text:format_transcript`, and `text:analyze`; translation/alignment are
enrichments rather than initial readiness.

## 3. Dashboard: Growth and retention

Create a dashboard named **Growth and retention**.

| Insight | PostHog setup |
|---|---|
| Visitor DAU | Trends → `$pageview` → unique users → daily |
| Visitor WAU | Same, weekly interval |
| Visitor MAU | Same, monthly interval |
| Learning DAU/WAU/MAU | Trends → `Meaningful learning activity` → unique users; make daily, weekly, and monthly tiles |
| Learning stickiness | Stickiness → `Meaningful learning activity`; compare daily users within each month |
| Signups | Trends → `user signed up` → total count; breakdown by `provider` |
| Course choice | Funnel → `supported courses viewed` → `course selected`; break down by `language` and `target_language`, then monitor `course selection failed` by `stage` |
| Guest-to-signup conversion | Funnel → `guest created` → `user signed up`; conversion window 30 days |
| Learning retention | Retention → first-time `Meaningful learning activity` → return to `Meaningful learning activity`; daily cohorts, show D1, D7, D14, D30 |
| Account retention | Retention → `user signed up` → `Meaningful learning activity`; weekly cohorts |

`users` rows are not signups: every new/expired browser session receives a
guest row. `user signed up` is emitted only when the first credential is
attached; `user signed in` is a returning account login.

## 4. Dashboard: Activation and content pipeline

Create **Activation and content**.

| Insight | PostHog setup |
|---|---|
| Core activation | Funnel → `guest created` → `video submitted` → `Content ready` → `First value reached`; ordered, 24-hour window; show conversion time |
| Submit-to-ready | Funnel → `video submitted` → `video processing completed`; breakdown by `language` and `transcript_source` |
| Videos submitted | Trends → `video submitted` → total count and unique users; breakdown by `language` |
| Pipeline success rate | Funnel → `video submitted` → `video processing completed`; 24-hour window |
| Processing latency | Trends → `video processing completed` → property value `processing_duration_ms`; show median and p90, with component tiles for `transcript_to_format_ms`, `format_to_interactive_ms`, `analyzer_rpc_ms`, and `analysis_persist_ms` |
| Transcription latency | Trends → `video transcription completed` → property value `time_to_transcript_ready_ms`; show median and p90, with separate property-value tiles for the download, R2 store, AssemblyAI, and transcript-persist stages |
| Failure rate | Trends with `Content failed` and `video submitted`; formula `failed / submitted * 100` |
| Failures by stage | Trends → `video processing failed` → total count; breakdown by `stage` |
| Wrong-course submissions | Trends → `video language detected` → total count; breakdown by `via` (`audio` or `captions`) and `from_language`. The worker emits it when a video is re-homed to the course matching its spoken language; the reader then emits `course switched` with `source = detected` |
| Audio language choice | Funnel → `video language prompted` → `video language confirmed` → `video processing completed`; monitor `video language confirmation failed` separately. The browser emits prompt exposure with `language` (top candidate) and `candidate_count`, and a failed save with the selected `language`. The API emits confirmation only after saving, with `detected_language`, final `language`, `changed_guess`, and `rehomed_from`. The worker's processing completion is the durable outcome. No transcript content or audio URL is captured. |
| First-value choice | Trends → `First value reached` → total count; breakdown by event name |

Review recordings for users who submitted but did not reach `video submitted`,
and for users whose content became ready but never reached first value.

## 5. Dashboard: Learning loop

### Welcome onboarding

`welcome lesson provisioned` is emitted by the Go user handler only after the
new user and private lesson copy commit. `welcome lesson opened` is emitted
when the authenticated GetText request serves that welcome copy (including SSR).
Both use the learner's UUID, deterministic per-text event IDs, and properties
`language`, `target_language`, `lesson_version`, `text_id`, and `thread_id`.
Opened measures content served, not confirmed playback or client rendering.

Track `welcome lesson provisioned` → `welcome lesson opened` → `First value
reached` → `video submitted` as the welcome activation funnel. Reuse durable
`word saved` and pronunciation outcomes for actual learning; do not count a
welcome copy as a learner video submission or pipeline completion.

Provisioning failures roll back user creation, so there is no durable user UUID
for a PostHog failure event. Monitor the API's `welcome provisioning failed`
operational logs and signup errors instead. Template preparation likewise emits
no learner analytics. Missing templates intentionally preserve empty signup.

Create **Learning loop**.

| Insight | PostHog setup |
|---|---|
| Assessment completion | Funnel → `vocabulary assessment started` → `vocabulary assessment completed`; 1-hour window |
| Assessment results | Trends → completion → property averages for `estimated_rank`, `false_alarm_rate`, and `newly_known_words` |
| Saved-to-reviewed | Funnel → `word saved` → `review answered`; 14-day window |
| Words saved/removed | Trends with `word saved` and `word removed`; total counts and unique users; breakdown by `source` |
| Anki import activation | Funnel → `anki transfer opened` → `anki import previewed` → `anki import completed` → `review answered`; 14-day window |
| Anki transfer reliability | Trends with `anki import completed`, `anki import failed`, `anki export completed`, and `anki export failed`; breakdown failures by `stage` and `reason` |
| Practice completion | Funnel → `practice session started` → `practice session completed`; 24-hour window |
| Reviews completed | Trends → `review answered` → total count; breakdown by `mode` |
| Review accuracy | Trends → `review answered` filtered `correct = true` and unfiltered total; formula `correct / total * 100` |
| Review latency | Trends → `review answered` → property value `latency_ms`; median and p90, breakdown by `mode` |
| Mastery movement | Trends → `review answered`; show average `mastery_before` and `mastery_after` as two series |
| Production participation | Funnel → `production attempt submitted` → `production attempt graded`; 1-hour window |
| Production quality | Trends → `production attempt graded`; average `total_points` and `target_use_outcome`; breakdown by `task_fulfilled` |
| Production grading failures | Trends → `production attempt failed` → total count and unique users |
| Pronunciation participation | Trends → `pronunciation attempt completed` → unique users and total count |
| Pronunciation quality | Trends → completion; average `pronunciation_score`, `accuracy_score`, `fluency_score`, and `completeness_score` |
| Pronunciation failure | Trends → `pronunciation attempt failed`; breakdown by `reason` |

For practice and assessment abandonment, use the inverse funnel cohorts
(`started` without `completed`) instead of emitting timeout events from the
browser.

## 6. Dashboard: Engagement and time

Create **Engagement and time**.

| Insight | PostHog setup |
|---|---|
| Active learning hours | Trends → `learning time recorded` → sum of `active_seconds`; formula `/ 3600` |
| Active time by surface | Same insight, breakdown by `route` |
| Average and median session duration | Sessions insight → session duration; create average and median tiles. Optionally filter to sessions containing a browser-owned learning event (`practice session completed` or video watch time) |
| Video starters | Trends → `video playback started` → unique users and total count |
| Video watch hours | Trends → `video watch time recorded` → sum of `watch_seconds`; formula `/ 3600` |
| Completion milestones | Trends → `video watch milestone reached` → unique users; breakdown by `milestone_percent` |
| Transcript-assisted viewing | Trends → `video transcript seeked` → unique users and total count |
| Video-to-learning conversion | Funnel → `video playback started` → `First value reached`; 24-hour window |

Prefer median and p90 session duration over a simple average. The custom active
time counter only advances while the tab is visible and the learner has
interacted in the previous minute; it is the better measure of learning time.

## 7. Event reference

| Event | Owner | Important properties |
|---|---|---|
| `$pageview` | Browser | `route` |
| `learning time recorded` | Browser | `active_seconds`, `route` |
| `guest created` | Go API | `has_account`, `language`, `target_language`, `course_source` (`inferred` from browser language \| `inferred_unsupported` guess not offered, fell back \| `default` no guess) |
| `user signed up`, `user signed in` | Go API | `provider`, `has_account`, `language`, `target_language` |
| `passkey registered`, `passkey removed` | Go API | `provider=passkey`, `language`, `target_language`; emitted only after the credential transaction commits |
| `passkey registration failed` | Go API | `provider=passkey`, `language`, `target_language`, fixed `stage` (`validation` \| `challenge` \| `verification` \| `persist`); no credential payload or error string |
| `credential linked` | Go API | `provider`, `has_account`, `language`, `target_language`; another OAuth credential was attached to an existing account |
| `supported courses viewed` | Go API | active `language` + `target_language`, `supported_course_count` |
| `course selected` | Go API | `language`, `target_language` |
| `course selection failed` | Go API | `language`, `target_language`, fixed `stage`; no error strings |
| `course switched` | Browser | `from`, `to` (course keys like `es-en`), `source` (`lockup` \| `mobile_bar`) |
| `video submitted` | Go API | `text_id`, `language`, `target_language` |
| `video submission failed` | SvelteKit | `language`, `target_language`, `stage` |
| `video transcription completed` | Worker | `text_id`, `language`, `target_language`, `provider`, `model`, counts, end-to-end `time_to_transcript_ready_ms`, worker `transcript_pipeline_ms`, and per-stage `*_ms` durations |
| `video processing completed` | Worker | `text_id`, both languages, `token_count`, `processing_duration_ms`, `transcript_source`, formatting/analysis interval and analyzer/lookup/persist `*_ms` durations |
| `video processing failed` | Worker | `text_id`, both languages, `stage`, `retry_count` |
| `text translation completed` | Worker | `text_id`, `source`, languages, `translated_token_count` |
| `video playback started` | Browser | `text_id`, `language`, `duration_seconds` |
| `video watch time recorded` | Browser | `text_id`, `watch_seconds`, `position_seconds` |
| `video watch milestone reached` | Browser | `text_id`, `milestone_percent` |
| `video transcript seeked` | Browser | `text_id`, `position_seconds` |
| `selection copied` | Browser | `text_id`, `language`, `source` (`custom_selection`), `token_count`; never selected text |
| `word saved`, `word removed` | Go API | `text_id`, both languages, `source` |
| `review answered`, `practice session started`, `vocabulary assessment started`, `vocabulary assessment completed`, `pronunciation attempt completed` | Go API | both languages plus each event's stable ID and low-cardinality mode/result metrics |
| `anki transfer opened` | Browser | `language`, `source` (`vocabulary`) |
| `anki import previewed` | Go API | `language`, `format`, aggregate create/merge/skip/schedule counts; never filenames, deck names, note fields, words, or translations |
| `anki import completed` | Go API | `language`, `format`, aggregate created/merged/skipped/schedule counts |
| `anki import failed` | Go API | `language`, `format`, fixed `stage` and `reason`; never parser error strings or imported content |
| `anki export completed` | Go API | `language`, `format`, word and schedule counts |
| `anki export failed` | Go API | `language`, `format`, fixed `stage` and `reason` |
| `vocabulary assessment started` | Go API | `assessment_id`, both languages, sizes |
| `vocabulary assessment completed` | Go API | both languages, rank/uncertainty/false-alarm/new-word counts |
| `practice session started` | Go API | session ID, both languages, `total_items`, `has_anchor_text` |
| `practice session completed` | Browser | session ID, item/accuracy counts |
| `review answered` | Go API | both languages, `mode`, `result`, `correct`, `latency_ms`, mastery before/after; typed recognition also includes `answer_match` (`canonical`, `dictionary_alternative`, or `none`) |
| `production attempt submitted`, `production attempt skipped` | Go API | attempt/session IDs, languages |
| `production attempt graded` | Worker | both languages, outcomes, points, bonuses, mastery before/after |
| `production attempt failed` | Worker | attempt/session IDs, both languages, retry count |
| `pronunciation attempt completed` | Go API | scores, both languages, token count, prosody status |
| `pronunciation attempt failed` | Browser | `reason`, `text_id` |
| `settings opened` | Browser | `language`, `source` (`mobile_bar`) |
| `setting changed` | Browser | `language`, `source` (`mobile_sheet`), `setting`, `value` |
| `feedback link clicked` | Browser | `language`, `source` (`desktop_menu` or `mobile_sheet`); opens the Reddit post composer |

### Retired trivia event contracts

Trivia has been removed. These event names and property definitions are kept
here as historical contracts because prior events may remain in PostHog; do
not reuse these names with different meanings.

| Event | Owner | Historical properties |
|---|---|---|
| `trivia question buzzed` | Browser | `language`, `sentence_index`, `revealed_word_fraction`, `wpm_band`, `difficulty_tier`; no submitted answer or clue text |
| `trivia run started` | Go API | `run_id`, both languages |
| `trivia question presented` | Go API | run/item IDs, both languages, `source`, `target_band`, `difficulty_level` |
| `trivia question answered` | Go API | run/item IDs, both languages, `source`, `target_band`, `difficulty_level`, `result`, `match_type`, `sentence_index`, `revealed_word_offset`, `strikes`, `streak`, `solved_count`, `latency_ms`, `wpm_band`, `strike_cause`; never answer text, lemma, clues, or glosses |
| `trivia run completed` | Go API | `run_id`, both languages, `solved_count`, `longest_streak`, `new_personal_best` |
| `trivia run abandoned` | Go API | `run_id`, both languages, `solved_count`, `strikes` |
| `trivia inventory generated` | Worker | `language`, `batch_id`, `accepted_count`, `rejected_count`, `model_version`, `prompt_version`, `critic_version` |
| `trivia inventory generation failed` | Worker | `language`, `batch_id`, bounded `failure_code`; terminal attempt only |

The feedback link is exposed in the desktop study footer and mobile settings
sheet. `feedback link clicked` records the handoff to Reddit. Reddit owns post
creation, so the app cannot observe posting success, failure, or review. The
older `feedback form opened`, `feedback submitted`, and
`feedback submission failed` events remain historical contracts; existing
`product_feedback` rows remain in the database.

## 8. Data-quality checks

Review monthly:

- Browser and backend events for one learner have the same distinct ID.
- `video processing completed` never materially exceeds `video submitted` for
  the same period (retries must not duplicate completion events).
- Practice and assessment completion never exceeds starts after allowing for
  sessions created before the reporting window.
- No event property contains learner text, URLs, OAuth data, or provider error
  payloads.
- Internal/test traffic is excluded.
- Event volume remains comfortably below the project limit; active-time events
  should be the largest custom stream, but only one per active minute.

## Video excerpt practice (current flow)

The practice funnel is `practice offer viewed` → `practice set started` →
`practice item answered` → `practice set completed`. A learner can begin from
an unfinished video; no due date is involved. Inspect conversion by language,
source, audio availability, and item kind. Do not use legacy scheduled set
counts as a denominator for this funnel.

| Event | Owner | Properties |
|---|---|---|
| `practice offer viewed` | Go API | `language`, `source` (`youtube`), `suggestion_count`, `audio_available`; no text or URL |
| `practice set started` | Go API, after commit | `language`, `source`, `set_id`, `audio_available`, `item_count` |
| `practice question prepared` | Worker, after commit | `language`, `source`, `set_id`, `question_source` (`generated` or `shared`), `question_count`; idempotent by set ID |
| `practice item answered` | Go API, after commit | `language`, `kind`, `status`, `correct`, `set_id`; idempotent by attempt ID |
| `practice word saved` | Go API, after commit | `language`, `source` (`video_practice`), `set_id` |
| `practice question failed` | Worker or Go API, terminal failure | `language`, `stage` (`generation` or `enqueue`); idempotent by set ID |
| `practice question omitted` | Go API, when its slot arrives | `language`, `stage` (`slot`); idempotent by set ID |
| `practice use graded`, `practice use failed` | Worker, terminal outcome | `language`, `status` or `stage`, and `points` when graded; idempotent by attempt ID |
| `practice set completed` | Go API, after commit | `language`, `source`, `set_id`; idempotent by set ID |
| `practice excerpt played`, `practice excerpt replayed` | Browser | `language`, `stage` (`opening` or `closing`); only after playback starts |

Track continuation as a later `video playback started` after a completed set,
joined by the authenticated distinct ID and time window. The browser never
reports answers, transcript content, lemmas, or video URLs to PostHog.

## Thread sharing

The funnel is `thread shared` → `thread share preview viewed` →
`thread imported` → the recipient's later learning activity. Preview views
from cookieless visitors are intentionally untracked until they take an action
and receive a guest user ID. Share IDs and URLs are never analytics properties;
browser analytics is not initialized on the preview page, and its server view
event contains only course metadata.

| Event | Owner | Properties |
|---|---|---|
| `thread shared` | Go API, after share creation; once per share ID | `thread_id`, `language`, `source` (`youtube`) |
| `thread share preview viewed` | SvelteKit, authenticated or guest visitor only | `language`, `target_language`, `source` |
| `thread imported` | Go API, after copy commit; once per recipient thread | `thread_id`, `language`, `target_language`, `source` |
| `thread import failed` | SvelteKit, failed import request | `language` (`unknown` when unavailable), `stage` (`import`), `source`; no error string |
| `thread share failed` | SvelteKit, failed share creation or revocation | `language` (`unknown` when unavailable), `source`, `stage` (`creation` or `revocation`) |
| `thread share revoked` | Go API, after revocation; once per share ID | `thread_id`, `language`, `source` |
