# Project: Language Tutor (Spanish MVP)

An AI-powered language tutor. The initial build targets Spanish; the domain model and services should stay language-agnostic so additional languages can be added later without rearchitecting.

## Stack
- Backend: Go
- Frontend: SvelteKit
- API Layer: ConnectRPC
- DB: PostgreSQL + pgvector + Redis

## Architecture
SvelteKit is the BFF (Backend for Frontend) — it owns SSR, routing, and session management, and calls Go microservices via ConnectRPC. The browser only ever talks to SvelteKit; Go services have no knowledge of the frontend.

pgvector backs retrieval over vocabulary/example-sentence embeddings (e.g. spaced-repetition content selection, semantic search over past lessons). Redis holds session/ephemeral state (e.g. in-progress exercise state, rate limiting).

Language is a first-class parameter, not a hardcoded assumption — schema, prompts, and services should take a language/locale identifier rather than assuming Spanish, even while Spanish is the only one implemented.

## Text analysis pipeline

Submitted text (raw text, or a YouTube URL whose transcript is fetched
server-side before analysis; other URL types and AI-generated text are
near-term extensions) is run through a linguistic analyzer that
annotates every token with its lemma, part-of-speech, morphology
(tense/mood/person/number), and a lemma-level frequency score. Frequency is
shown per lemma, not per conjugated form, so every conjugation of a verb
shows one consistent number. Analysis runs **once, at submission time**,
never recomputed per view.

The pipeline has three stages:

1. **SubmitText / SubmitURL** (ConnectRPC, `text.v1.TextService`) — the Go
   API inserts a `texts` row and does a fire-and-forget enqueue of an Asynq
   task (`text:analyze` for pasted/chat text, `text:fetch_transcript` for a
   YouTube URL — see below), then returns immediately. Enqueue failure never
   fails the request.
2. **Worker** (`backend/cmd/worker`, package `internal/text`) — a separate
   Go binary, not a goroutine in the API process (mirrors the take repo's
   resource-worker pattern). An Asynq server (`internal/jobs`, Redis-backed)
   dispatches each task type to a handler: `HandleAnalyze` loads the text
   row, calls the Python analyzer, resolves each token's lemma to a
   frequency via the `lemma_frequencies` table (batched lookup, not N
   queries), and writes `text_tokens` rows + sets `texts.analyzed_at` in one
   transaction; `HandleFetchTranscript` (for `source='youtube'`) downloads
   the video's transcript via `internal/youtube` and writes it as the text's
   content before handing off to `text:analyze`. There's still no explicit
   job-status enum — "analyzed" is inferred from `analyzed_at IS NOT NULL` —
   but retries/backoff/DLQ are no longer absent: a handler returning an
   error is retried by Asynq with backoff up to that task type's `MaxRetry`,
   then archived to Asynq's dead-task set. The one deliberate exception is
   translation (`HandleTranslate`): a failed Gemini call is treated as a
   non-fatal enrichment miss (translated_at is still set, tokens fall back
   to showing the lemma) rather than retried at the job level — a fast
   in-call retry for transient Gemini errors already lives in
   `translator_client.go`'s `generateWithRetry`.
3. **Analyzer service** (`analyzer/`, Python, internal-only) — a long-running
   ASGI server (uvicorn) with a spaCy Spanish model (`es_core_news_md`)
   loaded once at startup. Only the Go worker talks to it; the browser/
   frontend never does. It speaks the **Connect protocol via `connect-py`**
   (the official Buf-maintained Python implementation), not gRPC — this
   keeps one uniform RPC framework/codegen story across Go and Python (buf
   generates both), and avoids gRPC's h2c cleartext-transport wiring on the
   Go side. `connect-py` is beta, but the risk is well-contained here: the
   call is internal-only, unary-only, and low-volume.
4. **GetText / ListTexts** — return whatever tokens exist so far; before
   `analyzed_at` is set, `tokens` is empty. The (future) frontend polls
   these to detect when analysis completes.

**Known limitation — homographic lemma collisions.** spaCy's Spanish
lemmatizer is rule-based (keyed off POS + morphology), not contextual/
semantic. Forms that are morphologically identical across two different
verbs — e.g. the preterite of *ser* and *ir* both conjugate to "fue",
"fueron", etc. — cannot be disambiguated by tagging alone; it always
resolves to one lemma regardless of context. A bigger/transformer model
doesn't fix this, since it's a lemma-choice (word-sense) problem, not a
tagging-accuracy problem. True collisions are rare across Spanish (and most
languages), so the planned fix is a small curated list of known ambiguous
surface forms → multiple lemma candidates, surfaced to the user as
"could be X or Y" rather than silently picking one. This is a presentation
feature with no consumer until the hover UI exists, so it's deferred rather
than built now; it would require changing `Token`/`AnalyzerToken` from a
single `lemma`/`frequency` to a repeated candidate list.

## Lemma frequency data

`lemma_frequencies (language, lemma, frequency)` is seeded offline, not
computed at runtime. `analyzer/scripts/build_frequency_dict.py` downloads
hermitdave/FrequencyWords' `es_50k.txt` (MIT-licensed word-form frequency
counts from OpenSubtitles), lemmatizes each word-form with the *same* spaCy
pipeline used at runtime (avoiding lemma-key mismatches between the
dictionary and live analysis), and aggregates counts per lemma into
`data/es_lemma_freq.csv` (checked into git). `backend/db/seed/load_frequencies.go`
loads that CSV into Postgres via batched upserts, run manually:
`DATABASE_URL=... go run ./db/seed/load_frequencies.go`. Runtime containers
never need file access to the CSV — only Postgres.

## Tools
You have access to the buf cli for generating protos, which should be done at the root level. Proto codegen produces Go/Connect stubs into `backend/internal/gen` and Python/connect-py stubs into `analyzer/gen`, from the same `proto/` source of truth. You also have sqlc for generating go bindings for sql defined db access methods. Postgres schema changes go through goose migrations in `backend/db/migrations` (run via `goose -dir db/migrations up`), which double as sqlc's schema source.

## Rules (always apply)

### Database schema (production mode)
- The migration history is frozen. `00001_init.sql` is the squashed
  pre-launch schema and is applied to production; never edit, renumber, or
  delete it or any later migration file.
- Every schema change is a new, sequential goose migration in
  `backend/db/migrations` with both `Up` and `Down` sections. No in-place
  edits to an existing file, even for a typo — ship a follow-up migration.
- Migrations must be safe to apply against live data: additive changes
  (new table/column/index) are preferred; destructive or rewriting changes
  (drop, rename, type change, backfill) need a stated rollout plan (expand →
  backfill → contract across separate deploys) before being written.
- After adding a migration, regenerate sqlc (`sqlc generate` in `backend/`)
  and check the generated diff into the same commit.

### Before writing any code
- State what you're about to write and why this approach
- Name at least one alternative and why we're not using it

### Product analytics
- PostHog is the product analytics system. Treat analytics as part of a
  feature's acceptance criteria: for every user-visible feature, identify the
  exposure, success, failure, and meaningful outcome worth measuring.
- Use the existing analytics boundaries rather than importing an SDK at each
  call site: `frontend/src/lib/analytics.ts` in the browser,
  `frontend/src/lib/server/analytics.ts` in SvelteKit server code, and
  `backend/internal/analytics` in Go.
- Capture durable outcomes in the layer that owns the commit. Go API handlers
  own synchronous domain changes; workers own asynchronous completion and
  terminal failure. Browser events are for interactions the server cannot
  observe, such as playback, route views, and active time. Never infer a
  successful outcome from a click.
- Name custom events as lowercase `[object] [past-tense verb]`, reuse existing
  events, and put variants in properties rather than event names. Event names
  and property meanings are append-only contracts; update
  `docs/posthog-dashboards.md` whenever the taxonomy changes.
- Every event must use the authenticated/guest `users.id` UUID as its PostHog
  distinct ID. Do not use email, OAuth subject, a shared "anonymous" value, or
  a client-supplied ID for a server-side event.
- Include `language` and relevant low-cardinality dimensions such as source,
  mode, status, or stage. IDs may be included for correlation, but never send
  learner-authored text, transcripts, translations, answers, lemmas, video
  URLs/IDs, OAuth profiles, recordings, raw provider payloads, or error strings.
- Analytics is best-effort and must never fail, delay, or roll back product
  behavior. Emit success only after commit. For retryable work, emit failure
  only on the terminal attempt and design completion events to avoid duplicates.
- SDKs must be disabled when their environment token is absent so tests and
  local development make no network calls. Keep session replay at maximum
  privacy (`maskAllInputs` and `maskTextSelector: '*'`) unless the user
  explicitly approves a reviewed relaxation.
