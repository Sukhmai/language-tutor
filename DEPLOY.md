# Deployment Guide — amari.study

Self-hosted on the same DigitalOcean droplet as `take` (2GB; the 4GB
size wasn't available in the region at first deploy — see
[Swap + memory](#swap--memory) for what that constrains). All
services run as Docker containers built **on the droplet** from a git clone
(same reason as `widget`: local dev is Apple Silicon and cross-building
`linux/amd64` with buildx was unreliable — and the analyzer image is several
GB, so there's no GHCR push step either).

This project replaces `widget` on the droplet. Retire widget first (see
[Retire widget](#retire-widget)) — it frees memory and the Caddy site block
this project takes over.

## Architecture

The droplet already runs `take`'s Caddy bound to ports 80/443. Amari doesn't
get its own Caddy — its frontend joins the shared `web` Docker network so
take's Caddy can reverse-proxy `amari.study` to it.

```
Internet → take's Caddy (TLS + reverse proxy, ports 80/443)
              ├── <take domain>   → take frontend
              └── amari.study     → amari-frontend :3000  (SvelteKit BFF)
                                          │
                                          └── api :8080 (Go, ConnectRPC)
                                                 ├── db (Postgres + pgvector) :5432
                                                 └── redis :6379
                                     worker ──┬── db, redis
                                              └── analyzer :50051 (Python/spaCy)
```

Only `amari-frontend` is bridged onto `web`. The API, worker, analyzer, DB and
Redis are private to this compose project. The browser only ever talks to
SvelteKit; SvelteKit talks to the Go API over the project-internal network.

The frontend service is deliberately named `amari-frontend`, not `frontend`:
Compose registers every service name as a DNS alias on every network it
joins, and take's Caddy resolves *its* `frontend` on the same `web` network.
Don't rename it.

## Prerequisites

### DNS (one-time)

Add `A` records pointing at the droplet's IP:

- `amari.study`
- `www.amari.study` (redirected to the apex by Caddy, below)

### Droplet (one-time setup)

Docker, the Compose plugin and git are already installed for `take`/`widget`.
The `web` network already exists from widget's setup (`docker network ls`
should list it; if not: `docker network create web`).

#### Swap + memory

The analyzer loads each language's spaCy pipeline on first use and retains up
to two pipelines. Python's allocator may keep pages after a model is evicted,
so measure memory after using several languages, not just after startup. The
unused multilingual E5 embedding model has been removed from the runtime. On
a 2GB box that's also running take, measure idle and long-transcript memory.
`docker-compose.production.yml` caps the analyzer's *RAM* at 1.6GB with a 1GB
reservation; keep at least ~200MB of headroom below that cap for analysis
spikes. The cap isn't about killing
it: `mem_limit`
bounds physical memory, and past it the kernel swaps out the analyzer's own
pages (Docker allows swap up to another `mem_limit` before an OOM kill). The
point is to contain the pressure — without the cap, a spike would push
Postgres, the API, and take's containers to swap and slow the whole site;
with it, only the background analysis slows down. If it does get OOM-killed,
`restart: unless-stopped` brings it back and Asynq retries the job.

Expect memory use to be lower after removing E5, but retain swap as protection
for analysis spikes. Watch `analyzer_rpc_ms` p90 on the PostHog
"Processing latency" tile — if it climbs, resize to 4GB and raise the cap to
1.8GB/1.2GB. Swap is what makes this workable at all, so set it up first:

```bash
# On the droplet
fallocate -l 4G /swapfile
chmod 600 /swapfile
mkswap /swapfile
swapon /swapfile
echo '/swapfile none swap sw 0 0' >> /etc/fstab
sysctl vm.swappiness=10
echo 'vm.swappiness=10' >> /etc/sysctl.d/99-swap.conf
```

After the first deploy, check the split with `docker stats --no-stream`. If
the analyzer sits near its limit, raise `mem_limit` before considering a
droplet resize.

#### Deploy key for this repo

The repo is private, so the droplet needs its own read-only deploy key —
don't reuse take's, so a leak of one key can't expose both repos.

```bash
# On the droplet
ssh-keygen -t ed25519 -C "amari-deploy@droplet" -f ~/.ssh/amari_deploy -N ""
cat ~/.ssh/amari_deploy.pub
```

On GitHub: `language-tutor` repo → **Settings** → **Deploy keys** → **Add
deploy key** → paste the public key. Leave **Allow write access** unchecked.

Append a host alias to `~/.ssh/config` so git picks this key for this repo:

```
Host github.com-amari
    HostName github.com
    User git
    IdentityFile ~/.ssh/amari_deploy
    IdentitiesOnly yes
```

Clone using the alias (note `github.com-amari`, not `github.com`). The
remote URL encodes the alias, so plain `git pull` keeps using this key:

```bash
git clone git@github.com-amari:Sukhmai/language-tutor.git /opt/amari
```

#### Caddy site block

Take's Caddy (`/opt/take/Caddyfile`, mounted read-only into the `caddy`
container) is the ingress. Replace the `widget.tessera.love` block with:

```
amari.study {
    reverse_proxy amari-frontend:3000
}

www.amari.study {
    redir https://amari.study{uri} permanent
}
```

Take's `caddy` service is already attached to the `web` network (that was
done for widget), so only the Caddyfile changes. Restart Caddy so it picks it
up:

```bash
cd /opt/take
docker compose -f docker-compose.production.yml --env-file .env.production up -d --force-recreate caddy
```

Caddy provisions the Let's Encrypt cert on first request, so DNS must be
live before this. Mirror the Caddyfile change in the `take` repo too — the
file on the droplet is hand-managed, and a future take deploy that
re-copies it from the repo would otherwise drop the amari block.

## Third-party services

Everything below produces a value for `.env.production` (next section).

### Google OAuth

Create a **new** OAuth client for this app rather than reusing take's, so
the consent screen shows this product's name. In Google Cloud Console →
**APIs & Services** → **Credentials** → **Create credentials** → **OAuth
client ID** → Web application:

- **Authorized JavaScript origins:** `https://amari.study`
- **Authorized redirect URIs:** `https://amari.study/auth/google/callback`

> **Don't skip the redirect URI.** The callback path is built from
> `PUBLIC_APP_URL` in `frontend/src/lib/server/oauth.ts`
> (`${PUBLIC_APP_URL}/auth/google/callback`). On the take deploy this
> console step was forgotten and Google sign-in didn't work in production
> until the redirect URI was added. If you ever change `PUBLIC_APP_URL`,
> change the redirect URI in the console to match.

If the OAuth consent screen is still in **Testing** status, only listed test
users can sign in — publish it (or add testers) before sharing the URL.

### Cloudflare R2 (audio)

Production shares the existing dev bucket for now — reuse the
`R2_ACCOUNT_ID` / `R2_ACCESS_KEY_ID` / `R2_SECRET_ACCESS_KEY` /
`R2_BUCKET_NAME` values from `backend/.env`. The one change: **add
`https://amari.study` to the bucket's CORS `AllowedOrigins`** alongside the
local dev origin (`docs/audio-r2.md` has the policy). The presigned playback
URL is fetched directly by the browser, so a missing origin means the
welcome lesson renders but audio won't play.

Sharing the bucket means dev uploads and prod uploads sit side by side and
a local `texts` row can reference an object a prod user also references
(the welcome recording does exactly that). Harmless while it's just you;
split into a dedicated bucket + token before the dev environment is used
to delete objects.

### PostHog (analytics)

Follow `docs/posthog-dashboards.md` §1 for the project/token, and §2+ for
the actions and dashboards once events are flowing. One project token is
used in four places (browser, SvelteKit, Go API, worker) — set all four
variables to the same value. Remember to exclude your own account via a
cohort before trusting any dashboard.

### Anthropic (translation)

An API key with access to `ANTHROPIC_MODEL` (default `claude-haiku-4-5`).
Used by the worker for sentence/word translation and by `prepare_welcome`.

### AssemblyAI (transcription, optional)

Without `ASSEMBLYAI_API_KEY` the worker falls back to YouTube captions for
video submissions. Set it for diarized transcripts. Also required if you
prepare the welcome lesson on the droplet rather than copying it (see
"Welcome lesson").

### YouTube access from the droplet (required)

Full background, the option trade-offs, and the cookie-refresh runbook are
in `docs/youtube-access.md`; this is the deploy-time summary.

YouTube blocks every cloud-provider IP with "Sign in to confirm you're not
a bot", for captions and audio alike and on every yt-dlp player client — so
a bare worker can't fetch anything, even though the same code works from a
home IP. The fix is to route yt-dlp's traffic (only) through a residential
proxy: `YTDLP_PROXY_URL=http://user:pass@host:port` in `.env.production`.
Traffic is small (~20 MB per 20-minute video), so the smallest plan at any
residential-proxy vendor covers it.

Two further layers exist in the code and are documented in
`docs/youtube-access.md` for when the proxy alone stops being enough: a
throwaway-account cookies file (`YTDLP_COOKIES_FILE`) and a PO-token sidecar
(`pot-provider`, behind the `pot` compose profile; `YTDLP_POT_PROVIDER_URL`).
Neither is on by default.

Quick check from the droplet (add `--proxy "$YTDLP_PROXY_URL"` with the
value from `.env.production`):

```bash
docker exec amari-worker-1 yt-dlp --skip-download -q --print title \
  --js-runtimes node --proxy '<YTDLP_PROXY_URL>' \
  https://www.youtube.com/watch?v=<any video id>
```

### Azure AI Speech (shadowing, optional)

Without `AZURE_SPEECH_KEY`/`AZURE_SPEECH_REGION` the shadowing feature is
simply unavailable (the RPC returns FailedPrecondition). Region is the
resource's region string, e.g. `eastus`.

### Omnara (ask-a-tutor, optional)

Without `OMNARA_TOKEN` the AskService isn't mounted and the "Ask" ribbon
action is unavailable; everything else works. When set, `OMNARA_ORG_ID`,
`OMNARA_PROJECT_ID` and `OMNARA_AGENT_CONFIG` are all required. Use an
organization API key (`omnara_org_v1_...`). Agents are ephemeral and
per-turn; nothing to configure on the Omnara side for the new domain.

## Environment variables

The API offers Spanish ↔ English and French, German, and Italian ↔ English
courses. Seed the English reference data described under "English reference
data on an existing production database" before exposing English. For the
three newer languages, follow the [production language rollout](docs/prod-language-rollout-fr-de-it.md)
before deploying the release that offers them. The learner's native language
and each text's language determine the translation direction.

Create `/opt/amari/.env.production` on the droplet. One file is shared by
`api`, `worker`, `amari-frontend`, `migrate` and `tools`. Never commit it.

```env
# --- Shared ---

# Postgres. Host is the compose service name; password must match
# POSTGRES_PASSWORD below.
DATABASE_URL=postgres://languagetutor:CHANGE_ME@db:5432/languagetutordb?sslmode=disable
POSTGRES_PASSWORD=CHANGE_ME

# Redis (Go API/worker: Asynq queue; SvelteKit: sessions)
REDIS_URL=redis://redis:6379

# Session signing. Read by both the Go API and SvelteKit — must be one value.
JWT_SECRET=CHANGE_ME

# --- Go API + worker ---

ANALYZER_URL=http://analyzer:50051

ANTHROPIC_API_KEY=
ANTHROPIC_MODEL=claude-haiku-4-5

# Required on a cloud IP (see "YouTube access from the droplet"): residential
# proxy for yt-dlp traffic only
YTDLP_PROXY_URL=
# Further layers, off by default (docs/youtube-access.md)
YTDLP_COOKIES_FILE=
YTDLP_POT_PROVIDER_URL=

# Optional (see "Third-party services")
ASSEMBLYAI_API_KEY=
AZURE_SPEECH_KEY=
AZURE_SPEECH_REGION=

# R2 (private bucket; see docs/audio-r2.md)
R2_ACCOUNT_ID=
R2_ACCESS_KEY_ID=
R2_SECRET_ACCESS_KEY=
R2_BUCKET_NAME=

# Omnara (optional; all four required together)
OMNARA_API=https://api.omnara.com/v1
OMNARA_TOKEN=
OMNARA_ORG_ID=
OMNARA_PROJECT_ID=
OMNARA_AGENT_CONFIG=
# Optional; falls back to JWT_SECRET
ASK_TOKEN_SECRET=

# --- SvelteKit (BFF) ---

# Go API, reached over the compose network
TEXT_SERVICE_URL=http://api:8080
# adapter-node request body cap (default 512KB); raised for Anki deck uploads
BODY_SIZE_LIMIT=27262976

# Public URL. Builds the Google OAuth callback — see the warning above.
PUBLIC_APP_URL=https://amari.study

GOOGLE_CLIENT_ID=
GOOGLE_CLIENT_SECRET=

# --- PostHog (all four = the same project token; see docs/posthog-dashboards.md) ---
PUBLIC_POSTHOG_PROJECT_TOKEN=
PUBLIC_POSTHOG_HOST=https://us.i.posthog.com
POSTHOG_PROJECT_TOKEN=
POSTHOG_HOST=https://us.i.posthog.com
```

`GEMINI_API_KEY` from older local `.env` files is no longer read by
anything — leave it out.

## First deploy

Order matters: schema → reference data → services. The restore assumes an
empty database (it inserts rows with fixed UUIDs that user data later
references). The reference dump carries the already-prepared welcome lesson
along with the dictionary, so there's no provider call on first deploy —
see "Welcome lesson" for why that's safe and for the fallback of preparing
it on the droplet instead.

```bash
# On the droplet
cd /opt/amari

# 1. Build everything (analyzer downloads both spaCy language models)
docker compose -f docker-compose.production.yml --env-file .env.production --profile tools build

# 2. Schema
docker compose -f docker-compose.production.yml --env-file .env.production up -d db
docker compose -f docker-compose.production.yml --env-file .env.production \
  --profile tools run --rm migrate

# 3. Dictionary + welcome lesson — see "Dictionary data" for producing these.
#    The audio_assets row goes first: welcome_lessons references it.
docker exec -i amari-db psql -U languagetutor -d languagetutordb -v ON_ERROR_STOP=1 -q \
  -c "\copy audio_assets from stdin" < welcome_audio_asset.tsv
gunzip -c course_reference.sql.gz | docker exec -i amari-db psql -U languagetutor -d languagetutordb -v ON_ERROR_STOP=1 -q

# 4. Start everything
docker compose -f docker-compose.production.yml --env-file .env.production up -d
docker compose -f docker-compose.production.yml ps
```

Verify:

```bash
curl -I https://amari.study                 # 200 from SvelteKit via Caddy
curl -I https://www.amari.study             # 301 → https://amari.study/
docker compose -f docker-compose.production.yml logs --tail=50 worker analyzer
docker stats --no-stream                    # analyzer under its mem_limit
```

Then in a private browser window: sign in with Google (this is the
redirect-URI check), confirm the welcome lesson thread appears with
translations and that playback works (this exercises the R2 presigned URL
and its CORS policy), submit a YouTube URL and watch it analyze, and confirm
the `$pageview` / `guest created` events land in PostHog **Live events**.

## Dictionary data

The reference tables (frequency dictionary, lexemes/senses, probe lexicon,
pseudowords) are seeded offline. Spanish CSVs live under `data/`; English
CSVs live under `backend/tmp/reference/`. Both directories are **gitignored**,
so a clone on the droplet has no dictionary. For a fresh database, seed both
courses locally, then dump the reference tables and restore them on the
droplet. The same dump carries `welcome_lessons` (see "Welcome lesson"). For
an existing production database, use the English-only loader procedure below.

The vector columns are currently dormant. No runtime query uses them and the
offline E5 embedding backfill has been removed.

```bash
# Locally, against the dev DB (docker-compose.yml exposes it on 5433)
LOCAL_DB="postgres://languagetutor:languagetutor@localhost:5433/languagetutordb"

# From backend/, after migrations and after building the English CSVs.
# PYTHON must be 3.10+; the reference validator uses modern type hints.
DATABASE_URL="$LOCAL_DB" PYTHON=python3.12 scripts/load_reference.sh es en
DATABASE_URL="$LOCAL_DB" PYTHON=python3.12 scripts/load_reference.sh en es tmp/reference

pg_dump "$LOCAL_DB" \
  --data-only --no-owner --no-privileges \
  -t lemma_frequencies -t lexeme_frequencies -t lexemes -t lexeme_senses \
  -t probe_lexemes -t lemma_pseudowords -t welcome_lessons \
  | gzip > course_reference.sql.gz

# welcome_lessons.audio_asset_id references one audio_assets row. pg_dump has
# no row filter and the full table is dev junk, so pull just that row:
psql "$LOCAL_DB" -c "\copy (select * from audio_assets where id in (select audio_asset_id from welcome_lessons where audio_asset_id is not null)) to 'welcome_audio_asset.tsv'"

scp course_reference.sql.gz welcome_audio_asset.tsv root@<droplet-ip>:/opt/amari/
```

`pg_dump --data-only` orders table data by foreign-key dependency, so the
restore in "First deploy" step 3 applies cleanly after migrations. The
`audio_assets` row is restored *before* the dump in that step because
`welcome_lessons` has a FK to it; `ON_ERROR_STOP` will catch it if that
order is ever wrong.

The loaders also load probe lexemes and pseudowords when both CSVs exist.
Build those English files using the commands in
[`backend/db/seed/README.md`](backend/db/seed/README.md) before running the
English loader. Confirm nonzero rows for both source languages and that the
welcome lesson you want live is the `active` row before dumping:

```sql
select language, 'lemma_frequencies' as kind, count(*) from lemma_frequencies group by language
union all select language, 'lexeme_frequencies', count(*) from lexeme_frequencies group by language
union all select language, 'probe_lexemes', count(*) from probe_lexemes group by language
union all select language, 'lemma_pseudowords', count(*) from lemma_pseudowords group by language
union all select l.language, 'dictionary_senses', count(*) from lexeme_senses s
  join lexemes l on l.id = s.lexeme_id where s.source = 'dictionary' and s.status = 'canonical'
  group by l.language;
select version, active, audio_asset_id is not null as has_audio from welcome_lessons;
```

An English welcome lesson is optional for accepting English input: when no
active `en → es` lesson exists, new English learners start without a welcome
thread. Publish a reviewed English lesson separately when it is ready.

### English reference data on an existing production database

Do this **before** deploying the release that exposes English. Keep the CSVs
on the development machine; the production images do not contain them or the
Go toolchain. Build and review all five English artifacts as described in
[`backend/db/seed/README.md`](backend/db/seed/README.md), then validate them:

```bash
cd backend
python3.12 scripts/validate_reference.py en es tmp/reference
python3.12 scripts/review_reference.py en es tmp/reference 100
```

Take a production database backup before loading. On the droplet, find the
database container's private address. Then open an SSH tunnel from the
development machine; leave that command running in its own terminal:

```bash
# Droplet
docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' amari-db

# Development machine: replace both placeholders with the droplet details
ssh -N -L 15432:<database-container-ip>:5432 root@<droplet-ip>
```

In another local terminal, from `backend/`, connect through the tunnel and
load the English frequency, POS, Spanish sense, probe, and pseudoword data.
The wrapper validates the CSVs before its first database write. Use the
production password from `.env.production`; do not commit it:

```bash
export DATABASE_URL='postgres://languagetutor:<POSTGRES_PASSWORD>@localhost:15432/languagetutordb?sslmode=disable'
PYTHON=python3.12 scripts/load_reference.sh en es tmp/reference
go run ./db/seed/backfill_token_frequencies -language en
```

If the password contains URL punctuation, URL-encode it in `DATABASE_URL`.
The backfill is needed only for English texts analyzed before the reference
data was loaded. It updates token frequency and rank without rerunning
analysis. `load_senses` can retire dictionary entries removed from an older
artifact, so review the CSV and keep the backup before refreshing it later.

Verify the production rows through the same tunnel:

```bash
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 <<'SQL'
SELECT 'lemma_frequencies' AS kind, count(*) FROM lemma_frequencies WHERE language = 'en'
UNION ALL SELECT 'lexeme_frequencies', count(*) FROM lexeme_frequencies WHERE language = 'en'
UNION ALL SELECT 'probe_lexemes', count(*) FROM probe_lexemes WHERE language = 'en'
UNION ALL SELECT 'lemma_pseudowords', count(*) FROM lemma_pseudowords WHERE language = 'en'
UNION ALL SELECT 'dictionary_senses', count(*) FROM lexeme_senses s
  JOIN lexemes l ON l.id = s.lexeme_id
  WHERE l.language = 'en' AND s.target_language = 'es'
    AND s.source = 'dictionary' AND s.status = 'canonical';
SQL
```

All five counts must be nonzero. After deployment, select English in the
course switch, submit an English video, and confirm it reaches analyzed tokens
with frequency ranks and Spanish glosses. Check PostHog's `video submitted`,
`video processing completed`, and `video processing failed` events by
`language`; `word saved` and `review answered` show learning outcomes.

### Refreshing the dictionary later

Once users exist, don't re-run the restore — it'd collide on primary keys,
and truncating cascades into `user_words`. The loaders are upserts designed
for exactly this, so run them from your machine against the production DB
through an SSH tunnel to the container's IP (the DB publishes no host port):

```bash
# On the droplet: find amari-db's address on the compose network
docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' amari-db

# Locally: tunnel, then run the loader(s) whose CSV changed
ssh -N -L 15432:<that-ip>:5432 root@<droplet-ip> &
cd backend
DATABASE_URL="postgres://languagetutor:<POSTGRES_PASSWORD>@localhost:15432/languagetutordb?sslmode=disable" \
  go run ./db/seed/load_senses
```

`load_senses` deletes senses it doesn't replace and touches `user_words`
that pointed at them — read its header comment before running it on live
data. Take a backup first (below).

## Welcome lesson

`docs/welcome-lesson.md` says prepared payloads must never be copied between
databases because they embed database-local lexeme/sense UUIDs. That holds
when each database seeds its own dictionary. Here it doesn't: production's
`lexemes`/`lexeme_senses` *are* the local rows, UUIDs included (see
"Dictionary data"), so the locally prepared lesson resolves correctly on the
droplet. Copying it is preferred over re-running `prepare_welcome` there
because you ship the exact lesson you reviewed (a re-run gives slightly
different ASR timings and translations), and it avoids a `yt-dlp` download
from a DigitalOcean IP, which YouTube is prone to throttling.

The copy is two pieces, both handled in "First deploy" step 3:

1. The `welcome_lessons` rows and the one `audio_assets` row the active
   lesson references (in the reference dump).
2. The audio object itself in R2. Production uses the **same bucket as
   local dev** (same `R2_BUCKET_NAME` and credentials in `.env.production`),
   so the object — key `audio_assets.storage_key`,
   `texts/<uuid>/audio/<sha256>.mp4`, ~2MB — is already there. If that ever
   changes to a separate production bucket, copy that one object across
   before the first sign-in (e.g. `rclone copyto dev:<bucket>/<key>
   prod:<bucket>/<key>`); the API presigns by key, so nothing else changes.

If the local DB ever has no prepared lesson, or you'd rather exercise the
full pipeline on the droplet, prepare it there instead (needs R2 +
`ASSEMBLYAI_API_KEY` + `ANTHROPIC_API_KEY` in `.env.production`; downloads
the recording, stores audio in R2, transcribes, analyzes, translates —
a few minutes, idempotent per version):

```bash
docker compose -f docker-compose.production.yml --env-file .env.production \
  --profile tools run --rm tools
```

The `tools` image is built from the `worker` stage so it has the same
`yt-dlp`/`ffmpeg` the worker uses; if YouTube refuses the download, the fix
is the same as for the worker (rebuild to pick up the latest `yt-dlp`).

To publish a new recording later, either prepare it locally and re-copy
(dump `welcome_lessons` again — the version is unique, so only the new row
needs to land; flip `active` by hand if the dump's `active` collides with
the existing row on the partial unique index), or run it on the droplet
with flags passed through to the `tools` container:

```bash
docker compose -f docker-compose.production.yml --env-file .env.production \
  --profile tools run --rm tools --version welcome-es-en-v3 --video-url <NEW_YOUTUBE_URL>
```

A validation failure prints the draft UUID; after fixing the draft, pass it
as `--source-text` to activate without repeating the download and provider
calls. See `docs/welcome-lesson.md` for the other flags.

## Routine deploy

Pushing to `main` runs CI but does not deploy. To release, open GitHub
**Actions → CI and manual production deploy → Run workflow**, select `main`,
and run it. The workflow reruns CI and deploys that commit only if all checks
pass. One-time GitHub and droplet configuration is documented in
[`docs/automated-deploy-setup.md`](docs/automated-deploy-setup.md).

The manual deploy job builds immutable commit-tagged images on the droplet,
backs up Postgres when Goose reports pending migrations, applies those
migrations, starts the release, and verifies `https://amari.study/healthz`.
If verification fails, it restores the prior application images; migrations
stay applied, so every production migration must remain compatible with the
previous application release.

The commands below are the recovery path if GitHub or the restricted SSH path
is unavailable. The checkout is detached at the deployed commit, so do not
use a plain `git pull`.

```bash
ssh root@<droplet-ip>
cd /opt/amari
sudo -u amari-deploy -H git fetch origin main
SHA=$(sudo -u amari-deploy -H git rev-parse origin/main)
sudo -u amari-deploy -H ./scripts/deploy-production.sh "$SHA"
```

Use GitHub's **Run workflow** button for an ordinary retry so the deployment
has an audit trail.

For on-droplet text pipeline repair and unused guest cleanup, see
[`docs/production-maintenance.md`](docs/production-maintenance.md).

If the pull touched `backend/internal/welcome/` (transcript, recording URL
or prep logic), that doesn't change the active lesson by itself — publish a
new version as described under "Welcome lesson".

If the pull changed the mastery model (`backend/internal/mastery`), the
`recompute_mastery` replay isn't in the `tools` image yet; add its binary to
the `tools` target in `backend/Dockerfile` when it's first needed in
production, or run it through the SSH tunnel described under "Refreshing
the dictionary later".

## Updating a single service

Normal releases use the manually triggered workflow, even if only one service
changed. For an emergency rebuild/restart of the currently checked-out release:

```bash
# On the droplet; do not git pull first.
SHA=$(cat /var/lib/amari-deploy/current-release)
AMARI_IMAGE_TAG="$SHA" AMARI_RELEASE_SHA="$SHA" \
  docker compose -f docker-compose.production.yml --env-file .env.production build api
AMARI_IMAGE_TAG="$SHA" AMARI_RELEASE_SHA="$SHA" \
  docker compose -f docker-compose.production.yml --env-file .env.production up -d --no-build api
```

Service names: `api`, `worker`, `analyzer`, `amari-frontend`. Proto changes
(`proto/`) affect `api`, `worker`, `analyzer` and `amari-frontend` all at
once — rebuild all four. A new file under `backend/db/migrations/` means
running `migrate` before restarting `api`/`worker`.

## Database migrations

Schema changes are goose SQL files in `backend/db/migrations/`, applied by a
one-off `migrate` container built from the `migrate` target of
`backend/Dockerfile`. It has the `tools` profile so it never starts with a
plain `up -d`.

```bash
# Apply
SHA=$(cat /var/lib/amari-deploy/current-release)
AMARI_IMAGE_TAG="$SHA" AMARI_RELEASE_SHA="$SHA" \
  docker compose -f docker-compose.production.yml --env-file .env.production \
  --profile tools run --rm migrate

# Check current version without applying anything
AMARI_IMAGE_TAG="$SHA" AMARI_RELEASE_SHA="$SHA" \
  docker compose -f docker-compose.production.yml --env-file .env.production \
  --profile tools run --rm migrate status
```

Rerunning is always safe — goose tracks applied versions in
`goose_db_version`.

For the first language-pair migration on an existing production database,
follow [`docs/prod-migration-0001-to-0002.md`](docs/prod-migration-0001-to-0002.md).
Its compatibility boundary requires a coordinated deployment; the routine
deploy script cannot safely roll back the old application after that migration.
A fresh, empty database can apply all migrations during initial setup.

Migration history is frozen as of the production launch: `00001_init.sql`
is the squashed pre-launch schema, and every schema change since is a new
numbered file. Never edit an applied migration — goose won't re-run a
version it has already recorded, so an in-place edit silently diverges
production from the checked-in schema.

## Logs

```bash
docker compose -f docker-compose.production.yml logs -f api
docker compose -f docker-compose.production.yml logs -f worker
docker compose -f docker-compose.production.yml logs -f analyzer
docker compose -f docker-compose.production.yml logs -f amari-frontend
```

## Backups

Postgres is the only stateful service that needs backup (Redis holds
sessions and the Asynq queue; audio lives in R2).

```bash
# Manual backup (run on droplet)
mkdir -p /backups
docker exec amari-db pg_dump -U languagetutor languagetutordb | gzip > /backups/amari-$(date +%Y%m%d).sql.gz
```

Cron it alongside take's (which runs at 03:00):

```bash
crontab -e
# Add:
0 5 * * * docker exec amari-db pg_dump -U languagetutor languagetutordb | gzip > /backups/amari-$(date +\%Y\%m\%d).sql.gz
```

The dump above includes the schema (and `goose_db_version`), so restore it
into a fresh, **un-migrated** database — e.g. after `down -v` and
`up -d db` — not on top of one where `migrate` has already run:

```bash
gunzip -c /backups/amari-YYYYMMDD.sql.gz | docker exec -i amari-db psql -U languagetutor -d languagetutordb
```

## Reviewing product feedback

In-app feedback lands in `product_feedback`. `backend/scripts/feedback.sh`
lists unreviewed entries and marks them reviewed; it needs `psql` and a
`DATABASE_URL`, so run it through the SSH tunnel from "Refreshing the
dictionary later", or ad hoc on the droplet:

```bash
docker exec -it amari-db psql -U languagetutor -d languagetutordb \
  -c "select id, created_at, left(body, 120) from product_feedback where reviewed_at is null order by created_at"
```

## Retire widget

Widget is no longer active. Do this before the first amari deploy — it
frees ~500MB+ of RAM and the Caddy block amari reuses. Everything below is
on the droplet unless stated.

```bash
# 1. Final backup of its database (compose v2 default container name)
mkdir -p /backups
cd /opt/widget
docker compose -f docker-compose.production.yml --env-file .env.production \
  exec db pg_dump -U widget widgetdb | gzip > /backups/widgetdb-final-$(date +%Y%m%d).sql.gz
ls -la /backups/widgetdb-final-*.sql.gz   # confirm it's non-trivial in size

# 2. Stop and delete containers, the Postgres volume, and locally built images
docker compose -f docker-compose.production.yml --env-file .env.production down -v --rmi local

# 3. Remove the checkout (includes .env.production and the APNs .p8 key)
cd / && rm -rf /opt/widget

# 4. Remove its nightly backup job
crontab -e     # delete the `widget-db pg_dump` line (04:00)

# 5. Remove its deploy key and ssh alias
rm -f ~/.ssh/widget_deploy ~/.ssh/widget_deploy.pub
# and delete the `Host github.com-widget` block from ~/.ssh/config
```

Then, outside the droplet:

6. **Caddy** — the `widget.tessera.love` block in `/opt/take/Caddyfile` is
   replaced by the amari block in [Caddy site block](#caddy-site-block)
   (one Caddy restart covers both).
7. **DNS** — delete the `widget.tessera.love` A record.
8. **GitHub** — `widget` repo → Settings → Deploy keys → delete the droplet's
   key.
9. **Apple** — optional: in App Store Connect → the `daily` app → TestFlight,
   expire the external build so the tester's install stops working
   gracefully rather than failing against a dead API. The APNs key can be
   revoked under Certificates, Identifiers & Profiles → Keys.

Keep `/backups/widgetdb-final-*.sql.gz` until you're sure nothing in it is
needed; it's the only copy.
