# Production rollout: French, German, and Italian

This runbook installs the 2026-10-13 reference snapshot for `fr ↔ en`,
`de ↔ en`, and `it ↔ en` on the existing amari.study production database,
then deploys the application release that offers those courses. Run the data
load **before** the application deploy, and install the new welcome lessons
(section 6) **after** it. The six translation-sense files are
directional; frequency, POS, and probe files are per source language.

Run the database loaders from a development machine over an SSH tunnel. The
production images contain neither the CSVs nor the Go toolchain. This rollout
requires the post-launch schema with `lexeme_senses.target_language` (migration
`00002`); it does not add a language-specific migration. The local loader code
must include the shared-primary-lemma fix in
`backend/db/seed/load_senses/main.go`. Do not use an older checkout to seed
the three English-source pairs.

The archive is [generated reference data](../backend/db/seed/README.md), not
part of Git: `backend/tmp/reference/multilingual-reference-2026-10-13.tar.gz`.
It contains 22 CSVs, `multilingual_reference_manifest.json`, and the seeding
guide. Keep the archive on the development machine; no multi-gigabyte source
dumps need to go to the droplet.

## 1. Prepare and validate the local artifact set

From the repository root on the development machine, with the archive present.
Run validation in a child shell so a failed command reports an error without
closing your terminal. On success, the final `cd` and exports prepare your
current shell for section 2:

```bash
if bash -euo pipefail <<'BASH'
mkdir -p backend/tmp/prod-language-reference
tar -xzf backend/tmp/reference/multilingual-reference-2026-10-13.tar.gz \
  -C backend/tmp/prod-language-reference
cd backend
export ARTIFACT_DIR=tmp/prod-language-reference
export PYTHON=../analyzer/.venv/bin/python

"$PYTHON" - "$ARTIFACT_DIR" <<'PY'
import hashlib
import json
from pathlib import Path
import sys

directory = Path(sys.argv[1])
manifest = json.loads((directory / "multilingual_reference_manifest.json").read_text())
for filename, expected in manifest["artifact_sha256"].items():
    actual = hashlib.sha256((directory / filename).read_bytes()).hexdigest()
    if actual != expected:
        raise SystemExit(f"checksum mismatch: {filename}")
print(f"Verified {len(manifest['artifact_sha256'])} CSV checksums")
PY

for language in fr de it; do
  "$PYTHON" scripts/validate_reference.py "$language" en "$ARTIFACT_DIR"
  "$PYTHON" scripts/validate_reference.py en "$language" "$ARTIFACT_DIR"
done
BASH
then
  cd backend
  export ARTIFACT_DIR=tmp/prod-language-reference
  export PYTHON=../analyzer/.venv/bin/python
else
  echo 'Artifact preparation failed; inspect the error above before continuing.' >&2
fi
```

The validator must succeed for all six directions, including each new source
language's probe lexicon and pseudowords. If the local virtual environment is
unavailable, use Python 3.12 or newer for `PYTHON`.

## 2. Check and back up production

On the droplet as an operator with Docker and backup access:

```bash
if bash -euo pipefail <<'BASH'
cd /opt/amari
docker compose -f docker-compose.production.yml --env-file .env.production ps
mkdir -p /backups/amari-deploy
df -h / /backups/amari-deploy
free -h
docker stats --no-stream

umask 077
backup="/backups/amari-deploy/pre-languages-$(date -u +%Y%m%dT%H%M%SZ).sql.gz"
docker exec amari-db pg_dump -U languagetutor languagetutordb | gzip > "$backup"
gzip -t "$backup"
echo "$backup"

docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' amari-db
BASH
then
  echo 'Production checks and backup completed.'
else
  echo 'Production checks or backup failed; inspect the error above before continuing.' >&2
fi
```

Record the backup path and the database container IP printed by the last
command. Keep the existing application running during the reference load.

In a separate terminal on the development machine, open an SSH tunnel using
that IP; leave this terminal running until the verification is complete:

```bash
ssh -N -L '15432:<database-container-ip>:5432' 'root@<droplet-ip>'
```

In the original development-machine terminal, still in `backend/`, set the
database URL using the production password from `/opt/amari/.env.production`.
URL-encode punctuation in the password; do not put the password in a file in
the repository:

```bash
export DATABASE_URL='postgres://languagetutor:<URL_ENCODED_POSTGRES_PASSWORD>@localhost:15432/languagetutordb?sslmode=disable'
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -c 'SELECT current_database(), current_user;'
```

Confirm the target-language schema and existing English references. The first
query must print `t`; all five English counts must be nonzero. If the English
references are absent, seed `en → es` using the existing [deployment
guide](../DEPLOY.md#english-reference-data-on-an-existing-production-database)
before continuing. If the schema check fails, stop and follow the
[migration `00001` → `00002` runbook](prod-migration-0001-to-0002.md); do not
apply that compatibility-breaking migration as part of this data load.

```bash
test "$(psql "$DATABASE_URL" -Atc "SELECT count(*) = 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'lexeme_senses' AND column_name = 'target_language'")" = t
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 <<'SQL'
SELECT 'en frequency' AS kind, count(*) FROM lemma_frequencies WHERE language = 'en'
UNION ALL SELECT 'en POS', count(*) FROM lexeme_frequencies WHERE language = 'en'
UNION ALL SELECT 'en probe', count(*) FROM probe_lexemes WHERE language = 'en'
UNION ALL SELECT 'en pseudowords', count(*) FROM lemma_pseudowords WHERE language = 'en'
UNION ALL SELECT 'en to es senses', count(*) FROM lexeme_senses s
  JOIN lexemes l ON l.id = s.lexeme_id
  WHERE l.language = 'en' AND s.target_language = 'es'
    AND s.source = 'dictionary' AND s.status = 'canonical';
SQL
```

Capture the primary POS choices attached to the existing English-to-Spanish
dictionary. The new sense loader preserves these when adding another target.
Keep this shell open for the comparison after loading:

```bash
english_primary_before=$(psql "$DATABASE_URL" -Atc "
SELECT md5(coalesce(string_agg(l.lemma || ':' || l.pos, ',' ORDER BY l.lemma, l.pos), ''))
FROM lexemes l
WHERE l.language = 'en' AND l.is_primary_lemma
  AND EXISTS (
    SELECT 1 FROM lexeme_senses s
    WHERE s.lexeme_id = l.id AND s.target_language = 'es'
      AND s.source = 'dictionary' AND s.status = 'canonical'
  )")
```

## 3. Load the six directions

Still in `backend/` on the development machine, with the tunnel and
`DATABASE_URL` active, load each new source language. The wrapper validates
its CSVs, then loads frequency, POS, senses, probe lexemes, and pseudowords.
Each sense refresh is transactional and preserves matching dictionary IDs.

```bash
bash -euo pipefail <<'BASH'
for language in fr de it; do
  PYTHON="$PYTHON" scripts/load_reference.sh "$language" en "$ARTIFACT_DIR"
done
BASH
```

The child shell stops on failure. Inspect any error before continuing;
do not deploy the new application release with a partial reference load.

English frequency, POS, and probe data are already in production. Validate
and load only the three new English-to-target sense files, using the current
loader so those imports do not reset the existing English primary POS choices:

```bash
bash -euo pipefail <<'BASH'
for target in fr de it; do
  "$PYTHON" scripts/validate_reference.py en "$target" "$ARTIFACT_DIR"
  go run ./db/seed/load_senses \
    -language en -target-language "$target" \
    -file "$ARTIFACT_DIR/en_${target}_lemma_senses.csv"
done
BASH
```

Confirm that all three languages in each loop completed before moving to
verification. If there are previously analyzed
French, German, or Italian texts, run the existing frequency backfill for
those source languages after loading; new submissions do not need it:

```bash
# Only if that language already has analyzed texts from before this load:
# go run ./db/seed/backfill_token_frequencies -language fr
```

## 4. Verify the database before deploying

The new source-language counts should match this snapshot:

| Source | Frequency lemmas | POS rows | Probe lexemes | Pseudowords |
| --- | ---: | ---: | ---: | ---: |
| `fr` | 33,194 | 21,701 | 15,605 | 600 |
| `de` | 39,089 | 7,907 | 17,204 | 600 |
| `it` | 34,467 | 18,731 | 14,435 | 600 |

```bash
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 <<'SQL'
SELECT 'frequency' AS kind, language, count(*) FROM lemma_frequencies
WHERE language IN ('fr', 'de', 'it') GROUP BY language
UNION ALL SELECT 'POS', language, count(*) FROM lexeme_frequencies
WHERE language IN ('fr', 'de', 'it') GROUP BY language
UNION ALL SELECT 'probe', language, count(*) FROM probe_lexemes
WHERE language IN ('fr', 'de', 'it') GROUP BY language
UNION ALL SELECT 'pseudoword', language, count(*) FROM lemma_pseudowords
WHERE language IN ('fr', 'de', 'it') GROUP BY language
ORDER BY language, kind;
SQL
```

The dictionary-sense counts should match all six rows below. These counts
exclude provisional model senses.

| Source → target | Canonical dictionary senses |
| --- | ---: |
| `fr → en` | 32,058 |
| `de → en` | 32,292 |
| `it → en` | 32,618 |
| `en → fr` | 44,563 |
| `en → de` | 14,811 |
| `en → it` | 24,275 |

```bash
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 <<'SQL'
SELECT l.language AS source_language, s.target_language, count(*) AS sense_rows
FROM lexeme_senses s JOIN lexemes l ON l.id = s.lexeme_id
WHERE s.source = 'dictionary' AND s.status = 'canonical'
  AND (l.language, s.target_language) IN (
    ('fr','en'), ('de','en'), ('it','en'),
    ('en','fr'), ('en','de'), ('en','it')
  )
GROUP BY l.language, s.target_language
ORDER BY l.language, s.target_language;
SQL
```

Check that the English-to-Spanish primary choices stayed the same:

```bash
english_primary_after=$(psql "$DATABASE_URL" -Atc "
SELECT md5(coalesce(string_agg(l.lemma || ':' || l.pos, ',' ORDER BY l.lemma, l.pos), ''))
FROM lexemes l
WHERE l.language = 'en' AND l.is_primary_lemma
  AND EXISTS (
    SELECT 1 FROM lexeme_senses s
    WHERE s.lexeme_id = l.id AND s.target_language = 'es'
      AND s.source = 'dictionary' AND s.status = 'canonical'
  )")
test "$english_primary_before" = "$english_primary_after" && echo 'English primary POS preserved'
```

Do not deploy until the row counts and primary-POS comparison pass. Close the
SSH tunnel when finished; the application uses its private Compose database
connection, not this tunnel.

## 5. Deploy and smoke-test

Merge the release containing the unconditional course list, frontend language
codes, analyzer models, and loader fix to `main`. Pushing to `main` runs CI but
does not deploy. After the reference checks pass, use **GitHub → Actions → CI
and manual production deploy → Run workflow** on `main` as described in the
[deployment guide](../DEPLOY.md#routine-deploy). The workflow builds the
larger analyzer image on the droplet, applies any pending migrations in that
release, starts the services, and checks the public health endpoint. The
language reference load itself needs no new migration.

On the droplet after the workflow succeeds:

```bash
cd /opt/amari
docker compose -f docker-compose.production.yml --env-file .env.production ps
docker compose -f docker-compose.production.yml --env-file .env.production \
  logs --tail=100 analyzer worker api
docker stats --no-stream
docker inspect -f '{{.RestartCount}}' \
  "$(docker compose -f docker-compose.production.yml --env-file .env.production ps -q analyzer)"
```

In the app, set **I speak** to English and submit a short captioned video in
each of French, German, and Italian. Then set **I speak** to each new language
and submit a short captioned English video. This exercises all six directions.
Confirm analysis completes, tokens have frequency ranks, and glosses appear
in the learner's native language. Check a save and a review in each new source
language so the probe and learner paths are exercised. In PostHog, inspect `video submitted` →
`video processing completed` by `language` and `target_language`, failures by
`stage`, and the `word saved` / `review answered` outcomes. Check analyzer
memory and restart count again after switching among English, French, German,
and Italian; the analyzer keeps two spaCy pipelines resident and has a
1,600 MB RAM cap. The [deployment guide](../DEPLOY.md#swap--memory) explains
the 200 MB headroom target and swap behavior.

If processing fails or the analyzer repeatedly restarts, inspect worker and
analyzer logs and follow the [deployment recovery procedure](../DEPLOY.md#routine-deploy)
before admitting more traffic. A code rollback does not remove seeded
reference rows; those rows can remain for a later retry. This snapshot has
lower dictionary coverage for `en → de` than the other new directions
(82.7% of the top 1,000 English lemmas), so include that direction in the
manual gloss review. The current Italian spaCy model can also produce
incorrect lemmas for some inflected verbs; review a few real Italian captions
before declaring that course ready.

## 6. Install the 2026-10-14 welcome lessons (`en → es/fr/de/it`)

The new welcome recording is https://youtu.be/fgCufrNCqNk (same script and
narration for every language; only the glosses differ). Dev has the lessons
`welcome-en-es-v3`, `welcome-en-de-v6`, `welcome-en-fr-v7` and
`welcome-en-it-v6`. The Spanish-source `welcome-es-en-v4` is no longer used and is
left as it is.

**Build these on the droplet; do not copy the dev rows.** A lesson payload embeds
`lexeme_id` / `lexeme_sense_id` UUIDs that signup inserts under foreign keys, and
those IDs are generated per database (`gen_random_uuid()`). The fr/de/it reference
data was loaded into production in section 3, so its IDs differ from dev and a
copied lesson would make every new signup for that pair fail. Preparing on the
droplet resolves lexemes against production's own dictionary. This is the same
fallback `prod-migration-0001-to-0002.md` §2.6 describes.

**Prerequisites**

- Sections 1–5 are complete, so the fr/de/it/en reference data is loaded and
  the release is deployed. The `tools` image is built from the deployed commit.
- The release commit contains the welcome changes: `internal/welcome/welcome.go`
  (version `welcome-en-es-v3`, the new `VideoURL`), `internal/welcome/transcript.en.txt`
  (the "foreign language YouTube videos" wording), the `fgCufrNCqNk` entry in
  `nameCorrections` in `cmd/prepare_welcome/main.go`, and the **new, currently
  untracked** `cmd/prepare_welcome/derive.go`, `quality.go` and
  `quality_test.go`. Without `derive.go` the `--derive-from` flag below does not exist.
  Check `git status` before merging.
- `.env.production` has R2, `ASSEMBLYAI_API_KEY`, `ANTHROPIC_API_KEY` and
  `YTDLP_PROXY_URL` (the droplet's YouTube access depends on the proxy; see
  [youtube-access.md](youtube-access.md)).

**Record what is active now**, so there is a rollback target:

```bash
ssh root@<droplet-ip>
cd /opt/amari
# The deploy tags its images with the commit SHA; without this, `dc` would look
# for the nonexistent amari/tools:local.
export AMARI_IMAGE_TAG="$(git rev-parse HEAD)"
dc() { docker compose -f docker-compose.production.yml --env-file .env.production "$@"; }
docker image inspect "amari/tools:$AMARI_IMAGE_TAG" >/dev/null
dc --profile tools run --rm tools -h 2>&1 | grep -- '-derive-from'
docker exec amari-db psql -U languagetutor languagetutordb -c \
  "SELECT version, language, target_language, active FROM welcome_lessons ORDER BY created_at"
```

The `grep` must print the `-derive-from` flag; if it prints nothing, the deployed
commit lacks `derive.go` and you must not continue.

**Prepare the Spanish base lesson.** The binary's defaults are the new version,
video, embedded transcript and `en → es`, so no flags are needed. It downloads
the audio, stores it in R2, runs AssemblyAI, translates, plans excerpts, applies
the name-timing correction, and activates `welcome-en-es-v3` (deactivating the
previous `en → es` lesson in the same transaction). It takes a few minutes. If
validation fails it prints a draft UUID; rerun with `--source-text <uuid>` to
avoid repeating the download.

```bash
dc --profile tools run --rm tools
```

**Derive the other three from it.** Each run clones the base lesson into a scratch
draft, re-translates only the glosses into the target language, prints a gloss
quality line, and installs and activates the new version. The command refuses to
install (nothing changes) if the glosses are too poor. The audio, video, timings
and excerpts are shared with the base lesson, so nothing is downloaded again.

```bash
for pair in de:6 fr:7 it:6; do
  dc --profile tools run --rm tools \
    --derive-from welcome-en-es-v3 --target-language "${pair%%:*}" \
    --version "welcome-en-${pair%%:*}-v${pair##*:}"
done
```

The version names are only unique labels. If production already has any of
`welcome-en-de-v6`, `welcome-en-fr-v7` or `welcome-en-it-v6`, pick the next free
number: versions are immutable and a duplicate is refused.

In dev the quality lines read about 4–6% untranslated, all cognates or proper
nouns (`videos`, `in`, `menu`, `name`). Treat much more than that, or any empty
glosses, as a problem and do not proceed.

**Verify**

```bash
docker exec amari-db psql -U languagetutor languagetutordb -c \
  "SELECT version, language, target_language, active, audio_asset_id,
          payload->'text'->>'url' AS url,
          jsonb_array_length(payload->'excerpts') AS excerpts
   FROM welcome_lessons WHERE active ORDER BY language, target_language"
```

Expect four active `en → es/de/fr/it` rows with the same `audio_asset_id` and
`https://youtu.be/fgCufrNCqNk`, and 3 excerpts each. Then check that signup will
clone each one (this must report zero missing for every version; if not, do not
leave it active and use the rollback below):

```bash
docker exec -i amari-db psql -U languagetutor languagetutordb -v ON_ERROR_STOP=1 <<'SQL'
WITH t AS (
  SELECT w.version, (x->>'lexeme_id')::uuid AS lid, (x->>'lexeme_sense_id')::uuid AS sid
  FROM welcome_lessons w, jsonb_array_elements(w.payload->'tokens') x
  WHERE w.active AND w.language = 'en')
SELECT version, count(*) AS tokens,
  count(*) FILTER (WHERE lid IS NOT NULL AND NOT EXISTS (SELECT 1 FROM lexemes l WHERE l.id = t.lid)) AS missing_lexemes,
  count(*) FILTER (WHERE sid IS NOT NULL AND NOT EXISTS (SELECT 1 FROM lexeme_senses s WHERE s.id = t.sid)) AS missing_senses
FROM t GROUP BY version ORDER BY version;
SQL
```

Finally, in a fresh private browser window on https://amari.study, open the
welcome lesson with each learning language selected (Spanish, French, German,
Italian). Confirm the video plays, the paragraph play buttons seek, hovering
shows a gloss in that language, and the "Sukhmai" word is highlighted during
playback (the name correction). Each course shows its own gloss language.

**Rollback.** Activating is one lesson per course pair, enforced by a partial
unique index, so flip in a single transaction. Use the versions recorded before
the run (substitute the real names; skip a pair that had no previous lesson, in
which case deactivating it leaves new learners with the ordinary empty library):

```bash
docker exec -i amari-db psql -U languagetutor languagetutordb -v ON_ERROR_STOP=1 <<'SQL'
BEGIN;
UPDATE welcome_lessons SET active = false WHERE language = 'en' AND target_language = '<target>';
UPDATE welcome_lessons SET active = true  WHERE version = '<previous-version>';
COMMIT;
SQL
```

Activation only affects future signups; learners who already received a welcome
copy keep theirs.
