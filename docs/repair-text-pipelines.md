# Repair incomplete text pipelines

For commands run from an SSH session on the production droplet, use
[production-maintenance.md](production-maintenance.md). The commands below
are for a host with Go and direct access to the production services.

`backend/cmd/repair_texts` scans persisted text stages and queues the next
missing worker task. It prints its plan by default and changes nothing until
`--apply` is supplied. Run it against the same PostgreSQL and Redis instances
as the worker, from `backend/`:

```sh
DATABASE_URL="$PROD_DATABASE_URL" go run ./cmd/repair_texts
DATABASE_URL="$PROD_DATABASE_URL" REDIS_URL="$PROD_REDIS_URL" \
  go run ./cmd/repair_texts --apply
```

`DATABASE_URL` is required for both modes. `REDIS_URL` is required with
`--apply`, so a production database cannot accidentally be paired with a
local default queue.

For one text, use `--text-id=<uuid>`. `--older-than` defaults to `30m` so a
currently running stage is left alone; use `--older-than=0` only when you know
it is no longer running. `--limit` defaults to 500 candidate texts per run.
The command prints each selected task and a summary. Re-run the dry-run after
the worker catches up: an earlier repaired stage may reveal a later missing
stage. Enqueue failures make the command exit nonzero.

The command selects:

| Persisted state | Queued task |
| --- | --- |
| YouTube text has no content | `text:fetch_transcript` |
| YouTube content exists but is not formatted or analyzed | `text:format_transcript` |
| Content exists but is not analyzed | `text:analyze` |
| Analyzed text is not translated; or an unplanned translated video has no sentence translation rows | `text:translate` |
| Analyzed audio video lacks an alignment marker and token timings | `audio:align_text_tokens` |
| Ready video lacks an excerpt plan | `text:plan_excerpts` |

Translation and alignment can be queued together. Their worker handlers
schedule excerpt planning after they finish. Repair tasks use Asynq's retry
budget and a 24-hour uniqueness window, so a repeat operator run does not
queue another copy of the same pending repair task. A later run can retry an
old terminal failure.

The command never rewrites a completed excerpt plan. A plan marked complete
with zero excerpts can be valid; inspect such texts individually before using
`db/seed/replan_excerpts`, which deliberately requires explicit text IDs.
Similarly, a completed alignment with no timings may be a legitimate
enrichment miss. The repair command follows durable stage markers rather than
guessing from the absence of optional output.
