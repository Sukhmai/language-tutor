# Welcome lesson

New guests and direct OAuth signups receive a private copy of the active
prepared lesson in the same transaction that creates their user. The first
SSR request can therefore list the thread and render fully enriched tokens;
the existing `/` route redirects to that thread without waiting for a worker.
Guest upgrades and returning users do not get another copy. There is no
backfill of existing accounts. Deleting a welcome text does not recreate it.

The current version is `welcome-es-en-v2`: Spanish with English translations
and the welcome recording at https://www.youtube.com/watch?v=ntTsSyefIvc.
It includes stored audio and real word timings for playback, paragraph seeking
and Shadow. The previous transcript-only v1 remains unchanged for existing users.
No special frontend mode is used.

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
The audio is stored in R2 and transcribed by AssemblyAI for word timing evidence;
the reviewed script, not ASR spelling/punctuation, is used as the lesson content.
The script is sent to the configured translation provider. It creates an internal draft
with no browser session, validates enrichment, and atomically activates an
immutable database snapshot. Running the same active version again is a no-op.
Failed preparation leaves its draft for inspection and never replaces the
active lesson. No provider calls or background jobs occur during provisioning.

Prepared payloads contain database-local lexeme/sense IDs: do not copy the JSON
alone between databases. Run preparation in each deployment database. If no
active lesson exists, signup retains the ordinary empty-library behavior.

For this recording, ASR recognizes “Sukhmai” as “Sukhme”. A narrowly scoped
correction in the preparation command maps that provider word's actual timing
to the reviewed name, without modifying the raw transcription. No timings are
estimated. Validation refuses activation if any lexical token lacks timing.

## Replace the recording later

Prepare a new recording directly with the reviewed script:

```sh
go run ./cmd/prepare_welcome --version welcome-es-en-v3 --video-url NEW_YOUTUBE_URL
```

Alternatively, import the video normally, finish its analysis, translations,
stored audio and alignment, and ensure its content exactly matches the reviewed
UTF-8 transcript (including punctuation and paragraph breaks). Then publish a
new version using that source text's UUID:

```sh
go run ./cmd/prepare_welcome --version welcome-es-en-v3 --video-url NEW_YOUTUBE_URL --source-text SOURCE_TEXT_UUID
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
