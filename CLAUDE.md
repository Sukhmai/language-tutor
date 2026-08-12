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

Submitted text (raw text today; URLs/video transcripts and AI-generated
text are near-term extensions) is run through a linguistic analyzer that
annotates every token with its lemma, part-of-speech, morphology
(tense/mood/person/number), and a lemma-level frequency score. Frequency is
shown per lemma, not per conjugated form, so every conjugation of a verb
shows one consistent number. Analysis runs **once, at submission time**,
never recomputed per view.

The pipeline has three stages:

1. **SubmitText** (ConnectRPC, `text.v1.TextService`) — the Go API inserts a
   `texts` row and does a fire-and-forget `LPUSH` onto the `text:analyze`
   Redis list, then returns immediately. Enqueue failure never fails the
   request.
2. **Worker** (`backend/cmd/worker`, package `internal/text`) — a separate
   Go binary, not a goroutine in the API process (mirrors the take repo's
   resource-worker pattern). A blocking `BRPOP` loop pops a job, loads the
   text row, calls the Python analyzer, resolves each token's lemma to a
   frequency via the `lemma_frequencies` table (batched lookup, not N
   queries), and writes `text_tokens` rows + sets `texts.analyzed_at` in one
   transaction. No explicit job-status enum and no retries/DLQ in v1 —
   "analyzed" is inferred from `analyzed_at IS NOT NULL`.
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

### Pace
- One function, type, or component at a time — then stop

### Before writing any code
- State what you're about to write and why this approach
- Name at least one alternative and why we're not using it
