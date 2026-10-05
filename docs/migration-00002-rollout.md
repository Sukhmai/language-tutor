# Migration 00002 rollout

`00002_post_launch.sql` consolidates the unpublished 00003–00013 migrations.
Production has applied only `00001_init.sql`. The consolidated Up SQL has the
same statements in the same order as those migrations; its Down SQL reverses
their order.

## Production

The migration replaces source-only uniqueness keys with course-pair keys.
The application release currently running against `00001` still uses the old
`ON CONFLICT (user_id, lexeme_id)` key. Coordinate the first `00002` rollout:

1. Take a database backup and stop application writes, including API and worker
   processes.
2. Apply `00002` while the old application is stopped.
3. Start the pair-aware application release and verify its health before
   reopening traffic.

The current `scripts/deploy-production.sh` applies migrations while the old
application is running and automatically restores old images after a failed
health check. Those paths are **not safe for this first rollout** after `00002`
removes the old uniqueness keys. Update the deployment procedure for this
release or perform a coordinated maintenance deployment. Restore the database
backup before running old application images if the new release must be rolled
back; Goose Down can fail after data for multiple course pairs has been written.

## Existing development database

A dev database already at Goose version 13 cannot use the new file history as
is. Back it up if needed, then recreate that disposable database and apply
`00001` and `00002`. Do not run `00002` against the already migrated schema;
its columns and tables already exist there.
