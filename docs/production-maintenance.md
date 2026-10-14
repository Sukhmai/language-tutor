# Production maintenance: text pipelines and unused guest users

Run these commands **after SSHing into the droplet** as root or an operator
with Docker access and write access to `/backups/amari-deploy`. They use the
production Compose network and the `tools` image, which contains the
`repair_texts` and `prune_guests` binaries. The worker and database need to be running. Deploy a
release containing these binaries before following this runbook.

```sh
cd /opt/amari
export AMARI_IMAGE_TAG="$(git rev-parse HEAD)"
dc() { docker compose -f docker-compose.production.yml --env-file .env.production "$@"; }
dc ps
docker inspect --format '{{.Config.Image}}' "$(dc ps -q worker)"
```

The last command should show `amari/worker:$AMARI_IMAGE_TAG` (with the SHA
expanded). If it shows another release, deploy the current checkout
first. Then check the `tools` image, building it from the checked-out release
only if it is absent:

```sh
docker image inspect "amari/tools:$AMARI_IMAGE_TAG" >/dev/null || dc --profile tools build tools
```

The `tools` service reads `DATABASE_URL` and `REDIS_URL` from
`.env.production`; do not substitute localhost URLs on the host. `--no-deps`
leaves the already running services alone.

## 1. Find and resume incomplete text pipelines

First list the tasks the repair command would queue:

```sh
dc --profile tools run --rm --no-deps --entrypoint ./repair_texts tools
```

It prints each text UUID and its selected stage. The default age threshold is
30 minutes, and the run inspects up to 500 candidate texts. For one text:

```sh
dc --profile tools run --rm --no-deps --entrypoint ./repair_texts tools \
  --text-id=TEXT_UUID
```

After reviewing the output, enqueue the selected stages:

```sh
dc --profile tools run --rm --no-deps --entrypoint ./repair_texts tools --apply
```

The worker performs the work asynchronously. Check its logs and repeat the
dry run after it catches up. An earlier repaired stage can expose a later
missing stage. Repeating `--apply` while a repair task is still queued does
not add another copy within the tool's 24-hour uniqueness window.

```sh
dc logs --tail=150 worker
dc --profile tools run --rm --no-deps --entrypoint ./repair_texts tools
```

For one video, inspect its durable markers and excerpt count directly:

```sh
docker exec amari-db psql -U languagetutor -d languagetutordb -x -c "
SELECT t.id, t.analyzed_at, t.translated_at, t.audio_aligned_at,
       t.excerpts_planned_at,
       (SELECT count(*) FROM text_sentence_translations s WHERE s.text_id = t.id) AS sentences,
       (SELECT count(*) FROM video_excerpts e WHERE e.text_id = t.id) AS excerpts
FROM texts t WHERE t.id = 'TEXT_UUID';"
```

For a known stalled text, use `--text-id=TEXT_UUID --apply`. If a stage is
known to be idle but its previous marker is less than 30 minutes old, add
`--older-than=0`. Increase `--limit=500` if the default batch does not cover
the backlog. The tool resumes fetch, format, analysis, translation, audio
alignment, and excerpt planning through their normal worker handlers. It
does not replace an excerpt plan already marked complete; see
[repair-text-pipelines.md](repair-text-pipelines.md) for the stage rules.

## 2. Preview and prune unused guest users

`prune_guests` removes **untouched guest accounts**, including the welcome
lesson copies created for crawler or bot requests before lazy guest creation.
It does not delete an account with user activity, extra texts or threads, or
a live Redis session. Its default age threshold is seven days. It scans Redis
even in dry-run mode, so both production services must be available.

Preview the count first:

```sh
dc --profile tools run --rm --no-deps --entrypoint ./prune_guests tools
```

Deleting a user cascades to their provisioned welcome copy. Take a database
backup before applying a large cleanup:

```bash
set -o pipefail
umask 077
mkdir -p /backups/amari-deploy
backup="/backups/amari-deploy/pre-prune-$(date -u +%Y%m%dT%H%M%SZ).sql.gz"
docker exec amari-db pg_dump -U languagetutor languagetutordb | gzip > "$backup"
gzip -t "$backup"
echo "$backup"
```

Run the cleanup and verify the result with another dry run:

```sh
dc --profile tools run --rm --no-deps --entrypoint ./prune_guests tools --apply
dc --profile tools run --rm --no-deps --entrypoint ./prune_guests tools
```

The script deletes in batches of 500 and rechecks database activity at
deletion time. Use `--older-than=14d` for a stricter age cutoff or
`--batch=100` for smaller transactions. The `text_token_audio_timings_token_id_idx`
index (migration `00005`) must be present before pruning the old welcome
copies at scale; without it, foreign-key checks can scan the timing table for
each deleted token. Check that the index is valid before restarting a stalled
cleanup:

```sh
docker exec amari-db psql -U languagetutor -d languagetutordb -c "
SELECT i.relname, x.indisvalid, x.indisready
FROM pg_class i JOIN pg_index x ON x.indexrelid = i.oid
WHERE i.relname = 'text_token_audio_timings_token_id_idx';"
```

If a cleanup is already running slowly, stop its `prune_guests` container and
verify that its `DELETE FROM users u` query has ended before starting another.
Stopping `docker logs --follow` alone does not stop the container. The index
can be created directly on production before the next release if needed:

```sh
docker exec amari-db psql -U languagetutor -d languagetutordb -c \
  'CREATE INDEX CONCURRENTLY IF NOT EXISTS text_token_audio_timings_token_id_idx ON text_token_audio_timings (text_token_id);'
```

Migration `00005` uses `IF NOT EXISTS` so it can run after this direct index
creation. Check `indisvalid` is true afterward; a failed concurrent build can
leave an invalid index that needs to be dropped and retried. Then resume with
`--batch=10` to measure the new rate before using a larger batch. The script
does not remove every account associated with a bot; accounts with activity
are protected by design.
After a large cleanup, run routine PostgreSQL vacuum and statistics refresh
during a quiet period:

```sh
docker exec amari-db psql -U languagetutor -d languagetutordb -c 'VACUUM (ANALYZE);'
```
