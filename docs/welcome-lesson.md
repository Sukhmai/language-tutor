# Welcome lesson

New guests and direct OAuth signups receive a private copy of the active
prepared lesson in the same transaction that creates their user. A visitor
with no session is not given a user at all until they act: `/` renders the
active lesson for their picked course straight from
`welcome_lessons.payload` through the unauthenticated `welcome.v1.WelcomeService`
(lesson, timing and audio playback; see "One English video, many gloss
languages"), so crawlers and link previews get a real
200 page and create nothing. The first write (saving a word, asking, shadowing,
starting practice) calls `POST /api/session/start`, which creates the guest and
their copy; the client then replays the action against the copy's text id
(token positions are identical) and the reader stays mounted. A returning
learner's `/` renders their latest thread in place, with no redirect. See
`frontend/src/lib/server/visitor.ts` for which cookieless requests create a user.
Guest upgrades and returning users do not get another copy. There is no
backfill of existing accounts. Deleting a welcome text does not recreate it.

## One English video, many gloss languages

There is a single welcome video, in English: https://youtu.be/fgCufrNCqNk, script in
`backend/internal/welcome/transcript.en.txt`. The lessons differ only in the
language the glosses and sentence translations are in, so there is one active
lesson per `en → X` course pair:

| Version (dev) | Course | Role |
| --- | --- | --- |
| `welcome-en-es-v3` | `en → es` | base lesson, prepared from the video |
| `welcome-en-de-v6` | `en → de` | derived from the base |
| `welcome-en-fr-v7` | `en → fr` | derived from the base |
| `welcome-en-it-v6` | `en → it` | derived from the base |

Version numbers are only unique labels; each database has its own history, and
production's numbers may differ. `welcome.Version`, `VideoURL`, `Language` and
`TargetLanguage` in `internal/welcome/welcome.go` are the defaults for the base
lesson (`en → es`, currently `welcome-en-es-v3`).

The Spanish-source `welcome-es-en-v4` (video `ntTsSyefIvc`) is retired: nothing
prepares it any more (`transcript.es.txt` is no longer embedded; the file
remains only for reference). It may
still be the active `es → en` row in a database, which is harmless, and existing
users keep their copies. The old en→es video recordings `KLUftsvmVxw` and
`9n7bJiuFLZo` are likewise superseded.

Every lesson has stored audio, real word timings (playback, paragraph seeking and
Shadow), and the video's frozen excerpt plan (`video_excerpts`), which signup
clones with `excerpts_planned_at` so the practice hub shows excerpts
immediately. Preparation mode skips the queued `text:plan_excerpts` stage, so
`prepare_welcome` plans the draft itself before snapshotting, and `Validate`
requires a non-empty plan for video lessons. Older payloads (anything prepared
before the excerpt plan existed) carry no plan and their copies stay unplanned;
repair existing copies with `go run ./db/seed/plan_excerpts`.

**Which lesson a visitor gets.** The anonymous reader asks the visitor which
language they speak and which they are learning (`frontend/src/lib/welcomeChoice.ts`,
saved in the `welcome_native` / `welcome_language` cookies); nothing is inferred
from the browser. The course is always `en → hover`, where `hover` is the
learning language for an English speaker and the visitor's own language for
anyone else. Until both are picked, the Spanish-glossed lesson sits behind the
picker. Signup provisions the course pair the client sends, and falls back to
`en → es`. No special frontend mode is used.

The first practice worker to prepare a given excerpt of a welcome lesson
generates its two comprehension questions. The worker
caches a complete, validated pair by immutable lesson ID and token range;
later learners receive copies in their own practice sets without another model
call. A partial result is usable for that set but is not shared. Concurrent
first starts serialize around the cache fill. This also applies to already
published welcome versions, so no preparation rerun is needed.

## Prepare each database

Apply migrations before starting the updated API. From `backend/`, with the
appropriate `DATABASE_URL` and analyzer/provider credentials configured, prepare
the base lesson and then derive each gloss variant from it:

```sh
goose -dir db/migrations postgres "$DATABASE_URL" up
go run ./cmd/prepare_welcome                      # base: welcome.Version, en -> es
for pair in de:6 fr:7 it:6; do                    # pick the next free version number
  go run ./cmd/prepare_welcome --derive-from welcome-en-es-v3 \
    --target-language "${pair%%:*}" --version "welcome-en-${pair%%:*}-v${pair##*:}"
done
```

**Base lesson.** The command loads `backend/.env`, uses `ANALYZER_URL`,
`ANTHROPIC_API_KEY` and optional `ANTHROPIC_MODEL`, and analyzes/translates the
embedded `transcript.en.txt` once. The default video also requires `yt-dlp`,
`ffmpeg`, the existing R2 configuration and `ASSEMBLYAI_API_KEY`.
The audio is stored in R2, transcribed by AssemblyAI for word timing evidence,
and decoded locally into waveform peaks before the draft is published;
the reviewed script, not ASR spelling/punctuation, is used as the lesson content.
It creates an internal draft with no browser session, validates enrichment, and
atomically activates an immutable database snapshot, deactivating the previous
lesson for that course pair. Running the same active version again is a no-op.
Validation rejects a video draft without waveform peaks. An already published
version remains immutable, so a preparation fix applies only to new versions.
Failed preparation leaves its draft for inspection and never replaces the
active lesson. No provider calls or background jobs occur during provisioning.

**Gloss variants (`--derive-from`).** Clones the source lesson into a scratch
draft under the new target language, clears its glosses, re-runs only the
dictionary-gloss and translate stages, and snapshots the result as a new
immutable version. The video, transcript, audio asset (shared, not copied),
timings and excerpts are unchanged, and nothing is downloaded. It prints a gloss
quality line (content words, empty, untranslated) and refuses to install if the
glosses are too poor; cognates and proper nouns such as "video" and "menu" count
as untranslated, so a few percent is normal. It needs only `DATABASE_URL`,
`ANALYZER_URL` and `ANTHROPIC_API_KEY`, not R2, `yt-dlp` or AssemblyAI. The target
must be a supported pair for the source language and differ from the source
lesson's target.

Prepared payloads contain database-local lexeme/sense IDs: do not copy the JSON
alone between databases unless that database's dictionary rows are the same rows.
Run preparation in each deployment database (see
[prod-language-rollout-fr-de-it.md](prod-language-rollout-fr-de-it.md) section 6
for production). If no active lesson exists for a pair, signup retains the
ordinary empty-library behavior.

ASR hears “Sukhmai” as “Sukhme” or “Sufman”. `nameCorrections` in
`cmd/prepare_welcome/main.go`, keyed by YouTube video ID, maps the provider word
between “is” and “and” to the reviewed name using its actual timing, without
modifying the raw transcription. No timings are estimated, and the correction is
a no-op unless the neighbouring words match. Validation refuses activation if any
lexical token lacks timing, so add an entry (anchored to the new recording) when
a replacement video has the same issue. The current recording's entry reuses the
anchors of the earlier English recordings because the opening line is unchanged.

## Replace the recording later

Update `welcome.Version` and `VideoURL` (and `transcript.en.txt` if the script
changed), add a `nameCorrections` entry for the new video ID, then prepare the
base lesson and re-derive every gloss variant from it as above, each with a new
version name. Versions are immutable; reusing a name with different content is
refused.

To import the video through the normal pipeline instead, finish its analysis,
translations, stored audio and alignment, and ensure its content exactly matches
the reviewed UTF-8 transcript (including punctuation and paragraph breaks). Then
publish a new version using that source text's UUID:

```sh
go run ./cmd/prepare_welcome --version welcome-en-es-v4 --video-url NEW_YOUTUBE_URL --source-text SOURCE_TEXT_UUID
```

Use `--transcript PATH` if the final reviewed script changes. The command refuses
incomplete enrichment or a video without stored audio and lexical token timings.
Activation affects only future users; existing copies stay unchanged.
Use a fresh private browser session to test each version. Prepared audio assets
are shared, but texts, tokens and timing rows have fresh per-user IDs.
To prepare a transcript-only variant explicitly, use `--video-url=''` with a
new version name. After a validation failure, the printed draft UUID can be
passed as `--source-text` after correcting the draft; this avoids repeating
download and provider calls.

## Tests

```sh
go test ./internal/welcome ./internal/api ./internal/text
WELCOME_TEST_DATABASE_URL="$DATABASE_URL" go test ./internal/api -run Welcome -count=1
```

Integration tests create and drop uniquely named temporary schemas, without
changing the installed lesson or existing users. They cover immediate readiness,
ownership, OAuth, concurrent provisioning, audio remapping and immutability.
