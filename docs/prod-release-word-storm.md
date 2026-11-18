# Production release: Word Storm, learner-state platform, probe removal

Ships `word-storm` (commit `de15ce2`, merged to `dev` as `d677c22`) to
amari.study. The code release is the normal manual workflow. The part that
needs care is **reference data**: Word Storm's word pool is built from
`probe_lexemes` plus dictionary senses, and both were rebuilt in dev (pointer
senses, 2026-11-11; fr/de/it/es probe lexicons, 2026-11-17). Production has to
be reseeded from those artifacts **before** the new API starts.

Written 2026-11-18 from the repo and the dev database. **Nothing here has been
run against production.** Production already has fr/de/it from the Oct 13
rollout (per the owner), so this is a refresh of existing data. Step 1 records
the current counts as the "before".

## What ships

| Change | Needs manual work? |
| --- | --- |
| Migration `00005_storm_runs.sql` (new table `storm_runs`, additive) | No. The deploy workflow backs up and applies it. |
| Word Storm at `/practice/storm` (`StartStorm`/`FinishStorm`/`GetStormHighscores` on `PracticeService`) | **Yes: reference data** (step 3). |
| `learner.Record` single evidence write path; `source='storm'` evidence, weight 0.2 | No. |
| Probe quiz removed (`/assessment`, probe RPCs, IRT code, one Asynq task type) | No data change. `probe_lexemes` and probe tables are **kept** (Storm's pool). |
| Home `/` is now a static landing page; the reader moved to `/read`; sitemap and robots changed | No, but check it (step 6). |
| Pointer-sense rewrite (`analyzer/scripts/sense_pointers.py`) re-ranks senses and prunes the probe lexicon | **Yes, same reload** as above. |
| `recompute_mastery` replays stored weights | **No run needed** (see "Not needed"). |
| New environment variables | None. Checked the diff. |

## Do not use the Oct 13 tarball

`docs/prod-language-rollout-fr-de-it.md` §1 extracts
`backend/tmp/reference/multilingual-reference-2026-10-13.tar.gz`. That archive
**predates the pointer-sense rebuild**. Loading it would install the old sense
order and old probe lexicons. Use the loose CSVs instead:

| Artifact | Location | Built |
| --- | --- | --- |
| `es_*` (senses, probe, pseudowords) | `data/` | 2026-11-11 |
| `fr/de/it_en_lemma_senses.csv`, `en_fr/de/it/es_lemma_senses.csv` | `backend/tmp/reference/` | 2026-11-11 |
| `fr/de/it_probe_lexemes.csv`, `*_lemma_pseudowords.csv` | `backend/tmp/reference/` | 2026-11-17 |
| `multilingual_reference_manifest.json` | `backend/tmp/reference/` | 2026-11-17 14:33 |
| `en_probe_lexemes.csv`, `en_lemma_pseudowords.csv` | `backend/tmp/reference/` | 2026-09-30 (unchanged: English sense counts match, 8,666 probe lemmas) |
| frequency CSVs | `data/`, `backend/tmp/reference/` | unchanged since Oct 13 / Sep 30 |

These are gitignored, so they exist only on the dev machine. If they are lost,
rebuild with `backend/db/seed/README.md` ("French, German, and Italian courses",
"Build probe artifacts").

## 1. Inspect production first (read-only)

Open the SSH tunnel and set `DATABASE_URL` exactly as in
[prod-language-rollout-fr-de-it.md §2](prod-language-rollout-fr-de-it.md). Then:

```bash
# Migration level. Expect 4 if 00004_squashed is applied. 5 means storm_runs already exists.
psql "$DATABASE_URL" -Atc "SELECT max(version_id) FROM goose_db_version WHERE is_applied"

# What reference data is loaded, by language
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 <<'SQL'
SELECT 'lemma_freq' AS kind, language, NULL::text AS target, count(*) FROM lemma_frequencies GROUP BY language
UNION ALL SELECT 'lexeme_freq', language, NULL, count(*) FROM lexeme_frequencies GROUP BY language
UNION ALL SELECT 'probe', language, NULL, count(*) FROM probe_lexemes GROUP BY language
UNION ALL SELECT 'pseudoword', language, NULL, count(*) FROM lemma_pseudowords GROUP BY language
UNION ALL SELECT 'dict senses', l.language, s.target_language, count(*)
  FROM lexeme_senses s JOIN lexemes l ON l.id = s.lexeme_id
  WHERE s.source = 'dictionary' AND s.status = 'canonical' GROUP BY 1, 2, 3
ORDER BY 1, 2, 3;
SQL

# Which welcome lessons are live (and for which pairs)
psql "$DATABASE_URL" -c "SELECT version, language, target_language, active FROM welcome_lessons ORDER BY created_at"
```

Production already has fr/de/it from the 2026-10-13 rollout (confirmed by the
owner; that runbook was never annotated as done). So this release is a
**refresh**, not a first load. Expect counts close to the old runbook's §4
tables (probe fr 15,605 / de 17,204 / it 14,435; senses `fr→en` 32,058 etc.).
Save this output: it is the "before" for step 4, and the numbers should move
because the pointer rewrite adds senses and changes which lemmas are
probe-eligible. `es`, `en` and the welcome lessons are in the same state, and
step 3 reloads all five source languages so they share one set of rules.

If the counts are far from the old tables (for example an empty `probe` for a
language), stop and work out why before loading anything.

Also record, as the rollback reference, the primary-POS list for English (the
old runbook used an md5; see the warning in step 3 for why a list is better):

```bash
psql "$DATABASE_URL" -Atc "
SELECT l.lemma || ':' || l.pos FROM lexemes l
WHERE l.language = 'en' AND l.is_primary_lemma
ORDER BY 1" > /tmp/en-primary-before.txt
wc -l /tmp/en-primary-before.txt
```

## 2. Prepare, back up, tunnel

Follow `prod-language-rollout-fr-de-it.md` §2 for the backup (`pg_dump` to
`/backups/amari-deploy/`) and tunnel. **Skip its §1** (tarball extraction).
Instead validate the loose files, from `backend/`:

```bash
export PYTHON=../analyzer/.venv/bin/python
for pair in "es en data" "en es tmp/reference" \
            "fr en tmp/reference" "en fr tmp/reference" \
            "de en tmp/reference" "en de tmp/reference" \
            "it en tmp/reference" "en it tmp/reference"; do
  set -- $pair
  ( [ "$3" = data ] && export ARTIFACT_DIR=../data || export ARTIFACT_DIR=$3
    "$PYTHON" scripts/validate_reference.py "$1" "$2" "$ARTIFACT_DIR" ) || echo "FAILED: $pair"
done
```

All eight directions must pass. Eight directions, five sources: the
multilingual manifest only covers the fr/de/it/en files, not `es`.

Record the expected row counts from the files themselves, so step 4 does not
depend on dev's database:

```bash
for l in fr de it en; do echo "$l probe=$(( $(wc -l < tmp/reference/${l}_probe_lexemes.csv) - 1 )) pseudo=$(( $(wc -l < tmp/reference/${l}_lemma_pseudowords.csv) - 1 ))"; done
echo "es probe=$(( $(wc -l < ../data/es_probe_lexemes.csv) - 1 )) pseudo=$(( $(wc -l < ../data/es_lemma_pseudowords.csv) - 1 ))"
```

Dev's loaded counts (2026-11-18) for comparison: probe es 13,900 / en 8,666 /
fr 15,479 / de 17,069 / it 14,108; pseudowords 600 each except es, where dev holds
588 against 600 in the CSV. Treat the CSV count as authoritative and investigate
a mismatch. Dev's `es` copy is probably older.

## 3. Load the reference data

Run in the maintenance window and keep the old release running. **The probe
loader is `DELETE` then `INSERT` and is not one transaction**, so never
interrupt `load_probe_lexemes`: an interrupted run leaves that language with an
empty or partial probe lexicon. If that happens, just rerun the same command. The
old release's `/assessment` quiz may briefly report "no probe lexemes" for the
language being loaded; nothing else reads the table until the new API starts.

```bash
cd backend   # DATABASE_URL set via the tunnel, PYTHON as above

# Spanish (files in ../data)
PYTHON="$PYTHON" scripts/load_reference.sh es en ../data

# English as a source (frequency, POS, probe, pseudowords) plus en→es senses
PYTHON="$PYTHON" scripts/load_reference.sh en es tmp/reference

# fr / de / it as sources (frequency, POS, X→en senses, probe, pseudowords)
for l in fr de it; do
  PYTHON="$PYTHON" scripts/load_reference.sh "$l" en tmp/reference
done

# en → fr/de/it senses, loaded directly so English frequency/probe are not re-run
for t in fr de it; do
  go run ./db/seed/load_senses -language en -target-language "$t" \
    -file "tmp/reference/en_${t}_lemma_senses.csv"
done
```

Behaviour worth knowing before running it:

- `load_senses` preserves the UUIDs of matching dictionary senses, **adds** rows
  for pointer senses, and **deletes** dictionary senses no longer in the artifact.
  `user_words.lexeme_sense_id` and `word_contexts.lexeme_sense_id` are
  `ON DELETE SET NULL`, so nothing can fail on a foreign key, but a deleted
  sense a learner had pinned falls back to "no sense chosen". Expect a small
  number, since the rewrite mostly adds.
- The old runbook asserted that an md5 of English primary POS choices is
  unchanged. **That check is not valid for this release.** The pointer rules
  deliberately change which POS is primary for some lemmas (`perdido` is now
  ADJ, not VERB). Compare lists instead and review the differences:

  ```bash
  psql "$DATABASE_URL" -Atc "
  SELECT l.lemma || ':' || l.pos FROM lexemes l
  WHERE l.language = 'en' AND l.is_primary_lemma ORDER BY 1" > /tmp/en-primary-after.txt
  diff /tmp/en-primary-before.txt /tmp/en-primary-after.txt | head -40
  diff /tmp/en-primary-before.txt /tmp/en-primary-after.txt | grep -c '^[<>]'
  ```

  A handful of POS flips among participles and variant spellings is expected.
  Hundreds, or flips among common content words, mean stop and look.
- The frequency CSVs are unchanged since Oct 13, so the reload rewrites the same
  frequency values and **no token-frequency backfill is needed**.

## 4. Verify data before deploying

Row counts against the files (step 2) for `probe_lexemes` and
`lemma_pseudowords`, and the dictionary-sense counts below. These are dev's
counts after loading the same files. The old snapshot's numbers in
`prod-language-rollout-fr-de-it.md` §4 are **superseded**, because pointer senses
added rows.

| Source → target | Canonical dictionary senses (dev) |
| --- | ---: |
| `es → en` | 32,217 |
| `fr → en` | 32,301 |
| `de → en` | 32,535 |
| `it → en` | 32,757 |
| `en → es` | 22,065 |
| `en → fr` | 44,563 |
| `en → de` | 14,811 |
| `en → it` | 24,275 |

The number that matters most for Storm is the **word pool**: probe lemmas with a
primary lexeme and at least one canonical sense in the gloss language. This is
the same join `ListStormPool` runs:

```sql
SELECT pl.language, ls.target_language, count(DISTINCT pl.lemma) AS storm_pool
FROM probe_lexemes pl
JOIN lexemes l ON l.language = pl.language AND l.lemma = pl.lemma AND l.is_primary_lemma
JOIN lexeme_senses ls ON ls.lexeme_id = l.id AND ls.status = 'canonical'
  AND ((pl.language = 'en' AND ls.target_language IN ('es','fr','de','it'))
    OR (pl.language <> 'en' AND ls.target_language = 'en'))
GROUP BY 1, 2 ORDER BY 1, 2;
```

Dev's pools: `es→en` 13,900, `fr→en` 15,479, `de→en` 17,069, `it→en` 14,108,
`en→es` 8,666, `en→fr` 8,157, `en→it` 6,320, **`en→de` 3,743**.

**Product note, not a blocker:** `en→de` has a small pool (3,743) because German
dictionary coverage for English lemmas is thin (82.7% of the top 1,000). The
ramp has no ceiling, so a strong English-speaking German learner reaches the end
of the pool sooner, and the tail is noisier. Decide whether to offer Storm for
that pair at launch.

The old welcome lessons embed `lexeme_id` and `lexeme_sense_id` UUIDs in their
payload JSON, and signup inserts them under foreign keys. A sense deleted by the
reload would break signup for that pair. Re-run the clone check from
`prod-migration-0001-to-0002.md` §2.6 / `prod-language-rollout-fr-de-it.md` §6
**now**. It must report zero missing for every active lesson:

```sql
WITH t AS (
  SELECT w.version, (x->>'lexeme_id')::uuid AS lid, (x->>'lexeme_sense_id')::uuid AS sid
  FROM welcome_lessons w, jsonb_array_elements(w.payload->'tokens') x
  WHERE w.active)
SELECT version, count(*) AS tokens,
  count(*) FILTER (WHERE lid IS NOT NULL AND NOT EXISTS (SELECT 1 FROM lexemes l WHERE l.id = t.lid)) AS missing_lexemes,
  count(*) FILTER (WHERE sid IS NOT NULL AND NOT EXISTS (SELECT 1 FROM lexeme_senses s WHERE s.id = t.sid)) AS missing_senses
FROM t GROUP BY version ORDER BY version;
```

If any `missing_senses` is nonzero, do not deploy. Reinstall that pair's lesson
(step 7 mechanism) or restore from the backup.

Close the tunnel afterwards. The application uses the private Compose
connection.

## 5. Merge and deploy

1. Open and merge the `dev` → `main` PR on GitHub. The PR lists 7 older `dev`
   commits that `main` already has via the `Dev (#5)` squash; the file diff is
   just this release (108 files).
2. **Actions → CI and manual production deploy → Run workflow → `main`.**
3. The workflow checks goose status, takes `amari-pre-migrate-*.sql.gz` because
   `00005` is pending, applies it, starts the release, and checks
   `/healthz`. If verification fails it restores the prior app images while
   **leaving `00005` applied**. That is safe: it is additive and the old app
   ignores `storm_runs`.

The Storm word pool is cached in memory per API process (per language pair, for
the life of the process). Loading data **before** this deploy means the new API
builds its cache from the new data. If you ever reseed afterwards, restart `api`.

The deployed `tools` image is built from the release commit. Nothing in this
release needs a new tools binary.

## 6. Smoke test after deploy

On the droplet:

```bash
cd /opt/amari
docker compose -f docker-compose.production.yml --env-file .env.production ps
docker compose -f docker-compose.production.yml --env-file .env.production logs --tail=100 api worker
docker exec amari-db psql -U languagetutor languagetutordb -c "SELECT count(*) FROM storm_runs"
```

Then in the browser. **Interactive Storm play has not been browser-verified**
(animations, focus, sound, themes, the 700px layout; see `docs/word-storm.md`
"Known gaps"), so treat this as the first real test.

- `/practice/storm`, **per course pair you offer**: start a run, answer a few
  words with the keyboard, let it finish, check the score and the recap word
  sheet, and check `GetStormHighscores` shows the run. A pair with an empty pool
  fails here, so test all eight if you can, or at least `es→en`, `en→es`,
  `fr→en`, `en→de`.
- A finished run writes learner evidence and saves the words:
  `SELECT source, count(*), min(weight) FROM evidence_events WHERE source='storm' GROUP BY 1`
  should show rows with weight `0.2`.
- `/` loads as a static landing page **without creating a guest** (check the
  `users` count does not rise on a cookieless request), and `/read` loads the
  reader. Check `https://amari.study/sitemap.xml` and `/robots.txt`.
- A learner who already has threads still reaches their reader. `/` no longer
  redirects them straight into it, so confirm the nav gets them there.
- Old bookmarks and open tabs: `/assessment` and the probe RPCs are gone and
  return 404. A browser tab left open from before the deploy may error on its
  next probe call; a reload fixes it.
- Worker logs: the Asynq task type `vocab:backfill_probe_word_contexts` no longer
  has a handler. It was only enqueued after a probe quiz, so the queue should be
  empty. If an old task is pending it will be retried and then archived, which is harmless.

## 7. Welcome lessons: only if the step 4 check fails

Prod already has its welcome lessons, so nothing is rebuilt by default. They were
built against the Oct 13 senses, though, and the step 4 clone check is what
tells you whether this reload invalidated them. Only if it reports
`missing_senses` for a pair, rebuild that pair on the droplet with
[prod-language-rollout-fr-de-it.md §6](prod-language-rollout-fr-de-it.md)
(`--derive-from`; never copy dev rows, because the payload embeds per-database
UUIDs). That needs a deployed `tools` image from this release, plus R2,
AssemblyAI, Anthropic keys and `YTDLP_PROXY_URL`. Use the next free version
number for the pair. Until it is fixed, flip that pair back to a lesson that
passes the check, or deactivate it.

## Not needed (and why)

- **`recompute_mastery`.** The model did not change; only the replay now uses the
  stored `evidence_events.weight` instead of re-deriving it from `source`. Live
  writes already stored final weights, so `word_mastery` is already consistent.
  Running it would only rewrite derived caches. If you do run it, take a backup
  first, and note it is not in the `tools` image (`DEPLOY.md`: run through the
  tunnel).
- **Rebuilding the welcome lessons.** Prod already has them; rebuild only on a
  step 4 failure (step 7).
- **Migration backfill.** `00005` creates an empty table.
- **Dropping probe tables.** Deliberately kept; Storm needs `probe_lexemes`. The
  `vocab_probe_*` response tables are now unused, and dropping them would be a
  separate, destructive migration needing its own expand/contract plan.

## Still open (carried over, not part of this release)

- Bot-created guest users from before lazy guest creation (~5.8k as of 2026-10-05):
  preview with `prune_guests` (`docs/production-maintenance.md` §2). Undecided.
- Phase 3 verification from the 0001→0002 release was never confirmed.
- The prod DB password was pasted into a chat once; consider rotating.
- `shorts-product` is **not** in this release. Its migrations 00005–00014 are
  dev-only and get squashed and renumbered before it ships. Note that a dev
  database already holding goose version 5 needed `storm_runs` created by hand.
  Production has no such conflict (it is at 4).

## Rollback

| What went wrong | Action |
| --- | --- |
| Deploy health check fails | Automatic: the workflow restores the prior images. `00005` stays applied; no action needed. |
| Storm misbehaves, rest fine | Leave deployed. Nothing else depends on Storm. The route can be hidden by revert + redeploy. |
| Reference data is wrong | Restore the pre-load dump from `/backups/amari-deploy/`, or rerun the loaders with corrected CSVs. Code rollback does **not** undo seeded rows (they are harmless to the old release). |
| An interrupted probe load | Rerun that language's `load_reference.sh` (or `load_probe_lexemes`). |
| Signup broken for a course pair | A welcome-lesson payload references a deleted sense: fix per step 4's check, or flip the pair back to the previous lesson (`UPDATE welcome_lessons SET active ...`, see the 0001→0002 runbook rollback). |

## What was and wasn't verified

Verified in the repo and dev database: build, `go vet`, `go test ./...`,
`svelte-check` (0 errors), vitest (182 passing); migration `00005` is the only
new migration and numbering is gapless; no new env vars; dev's loaded counts match
the CSVs (except `es` pseudowords: 588 loaded vs 600); the dev→main tree diff is
exactly this release.

**Not** verified: production state (step 1 is the first look); the analyzer's
Python tests (skipped by request); browser play of Storm; the `/` and `/read`
behaviour change in a real browser; and the `en→de` experience with a 3.7k pool.
