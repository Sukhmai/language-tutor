# Production: first update (migration 00001 → 00002)

Run sheet for the first change to production since launch (2026-09-11). It
extends [`DEPLOY.md`](../DEPLOY.md). Where this file and `DEPLOY.md` disagree
for this release, follow this file.

**Do not use the routine "Run workflow" deploy for this release.** It applies
migrations while the old application is still serving traffic, and 00002 drops
the uniqueness keys the old application's `ON CONFLICT (user_id, lexeme_id)`
upserts rely on. Those writes would fail from the moment the migration
commits, and the script's automatic image rollback cannot undo a schema change.
This release is a short **maintenance-window deploy**: stop writers, back up,
migrate, load data, start the new release.

## What this release changes

| Area | Change | Consequence |
| --- | --- | --- |
| Schema | 00002 adds `target_language` to 8 tables, replaces source-only unique keys with course-pair keys, adds `user_active_course` (backfilled `es`→`en` for every user), video-practice tables, `video_excerpts`, `welcome_practice_questions`, `texts.audio_aligned_at`, `texts.excerpts_planned_at`, `welcome_provisions` pair key | Old app image is **incompatible** with the new schema |
| Courses | English → Spanish course | English reference data must be loaded — and **only after** 00002, because `load_senses` writes `lexeme_senses.target_language` |
| Welcome lessons | New `welcome-es-en-v4` carries the excerpt plan; new `welcome-en-es-v1` is the English-source lesson (recording `KLUftsvmVxw`, script `transcript.en.txt`) | Prod most likely has v2 (confirm in 1.1); both lessons must be shipped and activated. The `en→es` lesson needs the English reference data from 2.4 |
| Practice | Excerpt-based practice hub | Existing prod videos and welcome copies have no excerpt plan until `plan_excerpts` runs |
| Analyzer image | Adds `en_core_web_sm`, drops the E5/torch model | New image build; re-measure memory afterwards |
| Worker image | Adds `nodejs`, `yt-dlp[default]`, PO-token plugin | New image build |
| Compose | Image tags, healthchecks, `RELEASE_SHA`, optional `pot-provider` | Healthchecks need `/healthz` — the old images have none |
| Env | `YTDLP_PROXY_URL`, `YTDLP_COOKIES_FILE`, `YTDLP_POT_PROVIDER_URL` are read by the worker; nothing else is new | Confirm `YTDLP_PROXY_URL` is set; the other two may stay empty |

Not needed for this release (checked against `git diff 87e323e HEAD`):
`recompute_mastery` (`internal/mastery` is unchanged since launch),
`backfill_token_frequencies` (no English texts exist in prod yet), Caddy, DNS,
Google OAuth, R2 CORS.

## What was verified, and what was not

Verified on the dev machine on 2026-10-05:

- `00001` → `00002` applies on an empty scratch database in about 120 ms; the
  one test user was backfilled into `user_active_course`; `down` then `up`
  works on an empty schema.
- The welcome v4 export, temp-table import and FK check below, run end to end
  against a scratch database (payload md5 identical to dev). `welcome-en-es-v1`
  was prepared and activated in dev (232 tokens, 3 excerpts) but its export/import
  into a scratch database was **not** rehearsed; it uses the same commands.
- The new code builds and its unit tests pass.

**Not verified:** anything about the production database or droplet (state,
size, free disk, whether the deploy automation is installed), the integration
tests (`WELCOME_TEST_DATABASE_URL`), and a migration run against production-shaped
data. Step 1.3 below closes the last gap cheaply; do it.

## Overview

| Phase | Site | Where | Time |
| --- | --- | --- | --- |
| 0. Prerequisites | up | dev machine / GitHub | — |
| 1. Prepare | up | dev machine + droplet | build 10–40 min |
| 2. Maintenance window | **down** | droplet + tunnel from dev machine | ~15–30 min |
| 3. Verify | up | browser + droplet | 15 min |

Do phase 1 at a quiet hour: building the analyzer image on a 2 GB droplet that
is also serving traffic leans on swap.

---

## Phase 0 — Prerequisites

1. **Land the release commit.** The release must include the welcome-v4 /
   excerpt-clone change and the `db/seed/plan_excerpts` command, which are
   currently uncommitted in the working tree (together with unrelated frontend
   edits — decide what goes in). Commit including the regenerated sqlc output
   (`backend/internal/db/welcome.sql.go`), push to `main`, and wait for CI to
   pass on that commit. Record its full SHA:

   ```bash
   SHA=<40-character sha>
   ```

2. **Is the deploy automation installed on the droplet?** It was added on
   2026-09-17, after the first deploy, so it may never have been set up:

   ```bash
   ssh root@<droplet-ip>
   id amari-deploy && ls -l /var/lib/amari-deploy /usr/local/sbin/amari-deploy-entrypoint
   ```

   - Present → use **Path A** in step 2.9 (the script starts the release and
     records state).
   - Missing → use **Path B**; finish
     [`automated-deploy-setup.md`](automated-deploy-setup.md) *after* this
     release so later deploys are routine.

3. **Dev-machine tooling:** Go, `psql`, `python3.12`, `ssh` access to the
   droplet, and the English artifacts in `backend/tmp/reference/` (all five are
   present as of 2026-10-05: `en_lemma_freq.csv`, `en_lexeme_freq.csv`,
   `en_es_lemma_senses.csv`, `en_probe_lexemes.csv`, `en_lemma_pseudowords.csv`).
   Validate them now:

   ```bash
   cd backend
   python3.12 scripts/validate_reference.py en es tmp/reference
   python3.12 scripts/review_reference.py en es tmp/reference 100
   ```

4. **Schedule** the window and tell anyone using the site; there is no
   maintenance page, so Caddy returns 502 for `amari.study` while the frontend
   is stopped.

---

## Phase 1 — Prepare (site stays up)

### 1.1 Pre-flight on the droplet

```bash
ssh root@<droplet-ip>
cd /opt/amari
dc() { docker compose -f docker-compose.production.yml --env-file .env.production "$@"; }

dc ps                                   # db, redis, analyzer, api, worker, amari-frontend all up
df -h /                                 # need roughly 10 GB free for new images
free -m
cat /var/lib/amari-deploy/current-release 2>/dev/null || git rev-parse HEAD
grep -c '^YTDLP_PROXY_URL=.' .env.production   # expect 1
```

Record the running release as `OLD_SHA` (the file above, or `git rev-parse HEAD`
if the file does not exist) and snapshot row counts to compare after:

```bash
OLD_SHA=<value from above>
docker exec amari-db psql -U languagetutor -d languagetutordb -Atc "
select 'users', count(*) from users
union all select 'user_words', count(*) from user_words
union all select 'user_vocab_ability', count(*) from user_vocab_ability
union all select 'practice_sessions', count(*) from practice_sessions
union all select 'texts', count(*) from texts
union all select 'welcome_provisions', count(*) from welcome_provisions" | tee /root/pre-0002-counts.txt

docker exec amari-db psql -U languagetutor -d languagetutordb -c \
  "select version, active, audio_asset_id from welcome_lessons order by created_at"
```

The new unique indexes cannot be violated by existing rows: each one is the old
key plus `target_language`, and every existing row gets `target_language='en'`.

### 1.2 Tag the running images for rollback

The old compose file has no `image:` names and the script's own rollback tagging
only works while all four services are running, so do it by hand now:

```bash
for svc in analyzer api worker amari-frontend; do
  repo=amari/${svc/amari-frontend/frontend}
  docker image tag "$(docker inspect --format '{{.Image}}' "$(dc ps -q $svc)")" "$repo:pre-0002"
done
docker images --filter 'reference=amari/*:pre-0002'     # four images
cp docker-compose.production.yml /root/docker-compose.pre-0002.yml
```

### 1.3 (Recommended) rehearse against a copy of production

On the dev machine, restore last night's backup (taken at 05:00 by cron, or take
one now) into a scratch database and migrate it:

```bash
scp root@<droplet-ip>:/backups/amari-<YYYYMMDD>.sql.gz .
createdb -h localhost -p 5433 -U languagetutor amari_prod_copy   # password: languagetutor
gunzip -c amari-<YYYYMMDD>.sql.gz | psql "postgres://languagetutor:languagetutor@localhost:5433/amari_prod_copy" -v ON_ERROR_STOP=1 -q
cd backend
goose -dir db/migrations postgres "postgres://languagetutor:languagetutor@localhost:5433/amari_prod_copy?sslmode=disable" status   # version 1
goose -dir db/migrations postgres "postgres://languagetutor:languagetutor@localhost:5433/amari_prod_copy?sslmode=disable" up
dropdb -h localhost -p 5433 -U languagetutor amari_prod_copy
```

Any failure here is a failure you just avoided in production.

### 1.4 Check out and pre-build the release

Fetch and check out the release, then build every image **now** so the window
does not include a multi-GB analyzer build. The running containers are not
touched by a build.

```bash
cd /opt/amari
# as the deploy user if it exists (Path A), else root with the github.com-amari alias
sudo -u amari-deploy -H git fetch --prune origin main      # Path B: git fetch --prune origin main
git cat-file -e "$SHA^{commit}"
git status --porcelain --untracked-files=no                # must be empty
git checkout --detach "$SHA"

AMARI_IMAGE_TAG=$SHA AMARI_RELEASE_SHA=$SHA dc --profile tools build
docker images --filter "reference=amari/*:$SHA"             # api worker analyzer frontend migrate tools
```

If the build is killed (OOM), re-run it; layers are cached. The release is not
running yet, so a failed build costs nothing.

### 1.5 Stage the welcome files and open the tunnel (dev machine)

From `backend/`, export both lessons and the audio-asset rows they reference. v4
uses audio asset `36ff18f7-…`, `welcome-en-es-v1` uses `40f86cbd-…`; prod most
likely only has v2's `d482fdc6-…` (check the 1.1 output), so the asset rows must
be shipped too (the R2 objects are already in the shared bucket; confirm both
audio URLs load before the window):

```bash
for v in welcome-es-en-v4 welcome-en-es-v1; do
  psql "$DEV_DATABASE_URL" -c "\copy (select * from welcome_lessons where version='$v') to '$v.tsv'"
  psql "$DEV_DATABASE_URL" -c "\copy (select * from audio_assets where id=(select audio_asset_id from welcome_lessons where version='$v')) to '$v.audio_asset.tsv'"
done
```

Prepare the tunnel (the db container's address is stable until the container is
recreated; re-read it if you restart `db`):

```bash
# droplet
docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' amari-db
# dev machine, in its own terminal — leave running
ssh -N -L 15432:<that-ip>:5432 root@<droplet-ip>
# dev machine, other terminals (URL-encode the password if it has punctuation)
export PROD_DATABASE_URL='postgres://languagetutor:<POSTGRES_PASSWORD>@localhost:15432/languagetutordb?sslmode=disable'
psql "$PROD_DATABASE_URL" -Atc 'select 1'
```

**Everything in phase 1 is reversible and leaves the site up.** Stop here if
anything looks wrong.

---

## Phase 2 — Maintenance window (site down)

### 2.1 Stop the writers

`analyzer`, `db` and `redis` keep running. Queued Asynq tasks stay in Redis and
are picked up by the new worker; an in-flight task is retried.

```bash
dc stop amari-frontend
dc stop api worker
dc ps                                  # only db, redis, analyzer remain
```

### 2.2 Back up (after writes have stopped, so it is consistent)

```bash
mkdir -p /backups
BACKUP=/backups/amari-pre-0002-$(date -u +%Y%m%dT%H%M%SZ).sql.gz
docker exec amari-db pg_dump -U languagetutor languagetutordb | gzip > "$BACKUP"
gzip -t "$BACKUP" && ls -la "$BACKUP"          # non-trivial size; test passes
echo "$BACKUP"                                  # write this down for rollback
```

Do not continue without a valid backup. This backup, not Goose Down, is the
rollback.

### 2.3 Migrate

```bash
export AMARI_IMAGE_TAG=$SHA AMARI_RELEASE_SHA=$SHA
dc --profile tools run --rm migrate status     # 00001 applied, 00002 pending
dc --profile tools run --rm migrate            # "successfully migrated database to version: 2"
dc --profile tools run --rm migrate status     # both applied
```

If this fails, goose has rolled the failed migration back (it runs in one
transaction) and the database is still at version 1; the old images in
`:pre-0002` can be started immediately (see Rollback) — no restore needed.

### 2.4 English reference data (dev machine, through the tunnel)

```bash
cd backend
export DATABASE_URL="$PROD_DATABASE_URL"
PYTHON=python3.12 scripts/load_reference.sh en es tmp/reference
```

Verify all five counts are nonzero (query from `DEPLOY.md`, "English reference
data on an existing production database"):

```bash
psql "$PROD_DATABASE_URL" -v ON_ERROR_STOP=1 <<'SQL'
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

Skip `backfill_token_frequencies`: there are no English texts yet.

### 2.5 Ship the welcome lessons — inserted **inactive**

```bash
psql "$PROD_DATABASE_URL" -v ON_ERROR_STOP=1 <<'SQL'
BEGIN;
CREATE TEMP TABLE _aa (LIKE audio_assets);
\copy _aa from 'welcome-es-en-v4.audio_asset.tsv'
\copy _aa from 'welcome-en-es-v1.audio_asset.tsv'
INSERT INTO audio_assets SELECT * FROM _aa ON CONFLICT (id) DO NOTHING;
CREATE TEMP TABLE _wl (LIKE welcome_lessons);
\copy _wl from 'welcome-es-en-v4.tsv'
\copy _wl from 'welcome-en-es-v1.tsv'
UPDATE _wl SET active = false;
INSERT INTO welcome_lessons SELECT * FROM _wl;
COMMIT;
SQL
```

### 2.6 Check that both lessons will actually clone in prod — **do not skip**

The payload embeds `lexeme_id` / `lexeme_sense_id` UUIDs, and signup inserts
them under foreign keys. If any is missing in prod, **every new signup for that
course pair fails**. Prod's Spanish rows are supposed to be the dev rows (see
`DEPLOY.md`, "Welcome lesson") but dev has reloaded data since launch. The
English rows were just loaded by 2.4 from CSVs and are the likelier mismatch.

```bash
psql "$PROD_DATABASE_URL" <<'SQL'
WITH t AS (
  SELECT w.version, (x->>'lexeme_id')::uuid AS lid, (x->>'lexeme_sense_id')::uuid AS sid
  FROM welcome_lessons w, jsonb_array_elements(w.payload->'tokens') x
  WHERE w.version IN ('welcome-es-en-v4', 'welcome-en-es-v1'))
SELECT version, count(*) AS tokens,
  count(*) FILTER (WHERE lid IS NOT NULL AND NOT EXISTS (SELECT 1 FROM lexemes l WHERE l.id = t.lid)) AS missing_lexemes,
  count(*) FILTER (WHERE sid IS NOT NULL AND NOT EXISTS (SELECT 1 FROM lexeme_senses s WHERE s.id = t.sid)) AS missing_senses
FROM t GROUP BY version ORDER BY version;
SQL
```

Expect `welcome-en-es-v1 | 232 | 0 | 0` and `welcome-es-en-v4 | 224 | 0 | 0`.
**Activate only a lesson whose missing counts are both zero.**

- **v4 fails:** leave v2 active, finish the window, and re-prepare v4 on the
  droplet from the reviewed script (`DEPLOY.md`, "Welcome lesson": `--profile
  tools run --rm tools --version welcome-es-en-v4 --video-url …`, which resolves
  lexemes against prod's own dictionary). Excerpts for existing users are
  unaffected either way (2.8).
- **en v1 fails:** skip its activation in 2.7. English users get the ordinary
  empty library until you prepare it on the droplet after the window. The tools
  image only contains the binary, so mount the script from the checkout, and
  delete the unusable imported row first (versions are unique and an existing
  version with different content is refused):

  ```bash
  psql "$PROD_DATABASE_URL" -c "DELETE FROM welcome_lessons WHERE version='welcome-en-es-v1' AND NOT active"
  cd /opt/amari   # on the droplet
  dc --profile tools run --rm \
    -v /opt/amari/backend/internal/welcome/transcript.en.txt:/app/transcript.en.txt:ro \
    tools --version welcome-en-es-v1 --language en --target-language es \
    --video-url https://youtu.be/KLUftsvmVxw --transcript /app/transcript.en.txt
  ```

  This calls R2, AssemblyAI and Anthropic and downloads from the droplet (needs
  `YTDLP_PROXY_URL`); expect slightly different timings and translations than the
  dev lesson. On a validation failure, rerun with the printed `--source-text`.

### 2.7 Activate the lessons

```bash
psql "$PROD_DATABASE_URL" -v ON_ERROR_STOP=1 <<'SQL'
BEGIN;
UPDATE welcome_lessons SET active = false WHERE language = 'es' AND target_language = 'en';
UPDATE welcome_lessons SET active = true  WHERE version = 'welcome-es-en-v4';
UPDATE welcome_lessons SET active = true  WHERE version = 'welcome-en-es-v1';
COMMIT;
SELECT version, language, target_language, active FROM welcome_lessons ORDER BY created_at;
SQL
```

The deactivate and activate share one transaction because of the partial
unique index on active lessons (one active lesson per language pair). Omit the
`welcome-en-es-v1` line if it failed 2.6. Expect `es/en welcome-es-en-v4` and
`en/es welcome-en-es-v1` active.

### 2.8 Plan excerpts for existing videos

Gives every existing prod video, including welcome copies cloned from v2,
an excerpt plan so the practice hub is populated on first load:

```bash
cd backend
DATABASE_URL="$PROD_DATABASE_URL" go run ./db/seed/plan_excerpts
```

This step is required, not cosmetic: the reading view's `excerpts` checklist
step completes on `excerpts_planned_at`, so a video without a plan shows that
step as in progress and its page keeps polling indefinitely.

It reports `N planned, M skipped (not ready), 0 failed` and is idempotent;
"skipped" texts are not yet analyzed/translated/aligned and are planned by the
worker when their pipeline finishes. A nonzero `failed` exits 1 — re-run, and
investigate if it persists.

### 2.9 Start the new release

**Path A — deploy automation installed.** On the droplet:

```bash
cd /opt/amari
sudo -u amari-deploy -H ./scripts/deploy-production.sh "$SHA"
```

With the writers stopped the script cannot capture rollback images, so it
prints `cannot capture rollback image: … has no running container` and sets
`rollback_ready=false`. **That is intended here**: on a failed health check it
will leave the new release running for diagnosis instead of restarting old
images against the new schema. The migration step finds nothing pending and
takes no second backup. On success it records `current-release` and
`current-compose.yml` for future routine deploys and prints
`release <sha> is healthy`.

**Path B — no automation.**

```bash
cd /opt/amari
export AMARI_IMAGE_TAG=$SHA AMARI_RELEASE_SHA=$SHA
dc up -d --no-build
for i in $(seq 1 30); do
  curl -fsS https://amari.study/healthz | grep -F "\"release\":\"$SHA\"" && break; sleep 10
done
dc ps          # db redis analyzer api amari-frontend healthy; worker running
```

---

## Phase 3 — Verify

```bash
curl -I https://amari.study                   # 200
curl -fsS https://amari.study/healthz         # {"status":"ok","release":"<SHA>"}
dc logs --tail=100 api worker analyzer
docker stats --no-stream                       # analyzer under its 1.6 GB cap; note the numbers
```

Row counts must be unchanged for the old tables, and `user_active_course` must
have one row per user:

```bash
docker exec amari-db psql -U languagetutor -d languagetutordb -Atc "
select 'users', count(*) from users
union all select 'user_words', count(*) from user_words
union all select 'user_vocab_ability', count(*) from user_vocab_ability
union all select 'practice_sessions', count(*) from practice_sessions
union all select 'texts', count(*) from texts
union all select 'welcome_provisions', count(*) from welcome_provisions
union all select 'user_active_course', count(*) from user_active_course" | diff - /root/pre-0002-counts.txt
# expect only the new user_active_course line (equal to the users count)
```

In a **private browser window** (fresh guest):

1. A welcome thread appears with translations; audio plays.
2. `/practice` lists the welcome video **with excerpts** (not "processing").
3. Start an excerpt set — its comprehension questions are generated on first
   use (one Anthropic call, then cached per lesson and range).
4. Switch to English in the course switcher: the English welcome thread
   ("Welcome to Amari", English with Spanish glosses) opens with audio, word
   timings and excerpts in `/practice`. Then paste or submit an English text; it
   reaches analyzed tokens with frequency ranks and Spanish glosses.

With an **existing account**: saved words, review history and the Spanish course
are intact, and their old welcome video now shows excerpts.

Then watch PostHog **Live events** for `video processing failed` and API
5xx logs for the first day; check `docker stats` memory after the first long
analysis.

---

## Rollback

Fix forward when you can: most application problems after step 2.9 are
repairable without touching the schema. Roll back only if the new release
cannot serve and cannot be fixed quickly. **Never run `goose down`** once users
may have written data for both course pairs: Goose Down can fail then, and
the backup restore is exact.

**Case 1 — migration failed (step 2.3), database still at version 1.** Start
the old images; nothing to restore:

```bash
export AMARI_IMAGE_TAG=pre-0002 AMARI_RELEASE_SHA=$OLD_SHA
dc up -d --no-build amari-frontend api worker analyzer
```

**Case 2 — migrated, new release unusable.** Everything written since the
backup (step 2.2) is lost, which is why writers are stopped first.

```bash
dc stop amari-frontend api worker
docker exec amari-db psql -U languagetutor -d postgres -v ON_ERROR_STOP=1 \
  -c "DROP DATABASE languagetutordb WITH (FORCE)" -c "CREATE DATABASE languagetutordb"
gunzip -c "$BACKUP" | docker exec -i amari-db psql -U languagetutor -d languagetutordb -v ON_ERROR_STOP=1 -q

export AMARI_IMAGE_TAG=pre-0002 AMARI_RELEASE_SHA=$OLD_SHA
dc up -d --no-build amari-frontend api worker analyzer
curl -I https://amari.study
```

The old images have no `/healthz`, so compose will show them `unhealthy` under
the new compose file; judge them by `curl -I`, a sign-in, and the logs. If you
used Path A, point the state back at the old release
(`echo "$OLD_SHA" > /var/lib/amari-deploy/current-release`; restore
`/root/docker-compose.pre-0002.yml` over `current-compose.yml`) so the next
deploy script run captures the right rollback target. The `welcome_lessons` and
English reference loads are in the restored database's past, so they disappear
with the restore and are redone on the next attempt.

---

## After the release

- Delete `welcome-*.tsv` and the SSH tunnel; keep `$BACKUP` until you are
  confident (it is not in the 14-day deploy-backup pruning path).
- Finish [`automated-deploy-setup.md`](automated-deploy-setup.md) if you used
  Path B. From the next release on, the routine workflow applies — provided
  each new migration stays compatible with the previous application release,
  per the rule in `DEPLOY.md`.
- `DEPLOY.md` still says to load English reference data "before deploying the
  release that exposes English". For an existing database that has not yet
  applied 00002 that ordering is impossible; the order is migrate → load
  reference data → start the release, as above. Its `--version welcome-es-en-v3`
  example is also stale (v3 exists in dev and v4 is the latest).
- Optional hardening for the next schema contract change: make the deploy script
  stop writers before migrating when a migration is flagged as breaking, so the
  maintenance procedure is not manual.
