# Welcome lesson

New guests and direct OAuth signups receive a private copy of the active
prepared lesson in the same transaction that creates their user. A visitor
with no session is not given a user at all until they act: `/` renders the
active lesson for their locale's course straight from
`welcome_lessons.payload` through the unauthenticated `welcome.v1.WelcomeService`
(lesson, timing and audio playback), so crawlers and link previews get a real
200 page and create nothing. The first write (saving a word, asking, shadowing,
starting practice) calls `POST /api/session/start`, which creates the guest and
their copy; the client then replays the action against the copy's text id
(token positions are identical) and the reader stays mounted. A returning
learner's `/` renders their latest thread in place, with no redirect. See
`frontend/src/lib/server/visitor.ts` for which cookieless requests create a user.
Guest upgrades and returning users do not get another copy. There is no
backfill of existing accounts. Deleting a welcome text does not recreate it.

The current version is `welcome-es-en-v4`: Spanish with English translations
and the welcome recording at https://www.youtube.com/watch?v=ntTsSyefIvc.
It includes stored audio and real word timings for playback, paragraph seeking
and Shadow. The previous transcript-only v1 remains unchanged for existing users.
v4 also snapshots the video's frozen excerpt plan (`video_excerpts`), which
signup clones with `excerpts_planned_at` so the practice hub shows excerpts
immediately. Preparation mode skips the queued `text:plan_excerpts` stage, so
`prepare_welcome` plans the draft itself before snapshotting, and `Validate`
requires a non-empty plan for video lessons. v2/v3 payloads carry no plan and their
copies stay unplanned; repair existing copies with `go run ./db/seed/plan_excerpts`.
No special frontend mode is used.

The first practice worker to prepare a given excerpt of a welcome lesson
generates its two comprehension questions. The worker
caches a complete, validated pair by immutable lesson ID and token range;
later learners receive copies in their own practice sets without another model
call. A partial result is usable for that set but is not shared. Concurrent
first starts serialize around the cache fill. This also applies to already
published welcome versions, so no preparation rerun is needed.

## Prepare each database

Apply migrations before starting the updated API. From `backend/`, with the
appropriate `DATABASE_URL` and analyzer/provider credentials configured:

```sh
goose -dir db/migrations postgres "$DATABASE_URL" up
go run ./cmd/prepare_welcome
```

The command loads `backend/.env`, uses `ANALYZER_URL`, `ANTHROPIC_API_KEY` and
optional `ANTHROPIC_MODEL`, and analyzes/translates the embedded
`backend/internal/welcome/transcript.es.txt` once. The default video also requires
`yt-dlp`, `ffmpeg`, the existing R2 configuration and `ASSEMBLYAI_API_KEY`.
The audio is stored in R2, transcribed by AssemblyAI for word timing evidence,
and decoded locally into waveform peaks before the draft is published;
the reviewed script, not ASR spelling/punctuation, is used as the lesson content.
The script is sent to the configured translation provider. It creates an internal draft
with no browser session, validates enrichment, and atomically activates an
immutable database snapshot. Running the same active version again is a no-op.
Validation rejects a video draft without waveform peaks. An already published
version remains immutable, so this preparation fix applies to new versions;
running the command again with `welcome-es-en-v2` does not add peaks to v2.
The same holds for excerpts: publish `welcome-es-en-v4` to get them for new users.
Failed preparation leaves its draft for inspection and never replaces the
active lesson. No provider calls or background jobs occur during provisioning.

Prepared payloads contain database-local lexeme/sense IDs: do not copy the JSON
alone between databases. Run preparation in each deployment database. If no
active lesson exists, signup retains the ordinary empty-library behavior.

For this recording, ASR has recognized “Sukhmai” as “Sukhme” and “Sufman”. A
narrowly scoped correction in the preparation command maps the provider word
between “llamo” and “y” to the reviewed name using its actual timing, without
modifying the raw transcription. No timings are estimated. Validation refuses
activation if any lexical token lacks timing.

## English-source lesson (`en→es`)

`welcome-en-es-v1` is the welcome lesson for English-source learners: English
content with Spanish translations, recording https://youtu.be/KLUftsvmVxw, script
in `backend/internal/welcome/transcript.en.txt`. Signup and the course switcher
select the lesson by language pair, so no code change activates it. Prepare it per
database with:

```sh
go run ./cmd/prepare_welcome --version welcome-en-es-v1 \
  --language en --target-language es \
  --video-url https://youtu.be/KLUftsvmVxw \
  --transcript internal/welcome/transcript.en.txt
```

ASR hears “Sukhmai” as “Sukhme”; `nameCorrections` in `cmd/prepare_welcome`
reuses the provider word's real timing, anchored between “is” and “and”. Add an
entry there (keyed by YouTube video ID) when a new recording has the same issue.

## Replace the recording later

Prepare a new recording directly with the reviewed script:

```sh
go run ./cmd/prepare_welcome --version welcome-es-en-v5 --video-url NEW_YOUTUBE_URL
```

Alternatively, import the video normally, finish its analysis, translations,
stored audio and alignment, and ensure its content exactly matches the reviewed
UTF-8 transcript (including punctuation and paragraph breaks). Then publish a
new version using that source text's UUID:

```sh
go run ./cmd/prepare_welcome --version welcome-es-en-v5 --video-url NEW_YOUTUBE_URL --source-text SOURCE_TEXT_UUID
```

Use `--transcript PATH` if the final reviewed script changes. The command refuses
incomplete enrichment or a video without stored audio and lexical token timings.
Activation affects only future users; existing test copies stay unchanged.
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
