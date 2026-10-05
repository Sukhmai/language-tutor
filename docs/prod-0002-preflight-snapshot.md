# Prod pre-0002 snapshot (step 1.1)

Captured 2026-10-05 on the droplet, before the 0001 → 0002 release. Compare against
this in Phase 3. The same counts are on the droplet at `/root/pre-0002-counts.txt`.

## Row counts

```
users|5849
user_words|3892
user_vocab_ability|2
practice_sessions|49
texts|5860
welcome_provisions|5849
```

After the release, all of these must be unchanged, and `user_active_course` must
equal the users count (5849).

## Welcome lessons

| version | active | audio_asset_id |
| --- | --- | --- |
| welcome-es-en-v1 | f | (none) |
| welcome-es-en-v2 | t | d482fdc6-9bb4-487d-9e89-2f0aa7c43353 |

v2 is the active lesson, as expected. v4 and `welcome-en-es-v1` are shipped in 2.5.

## Droplet state

- Services up for 3 weeks: analyzer, api, db, frontend, redis, worker.
- Disk: 37 GB free of 87 GB (58% used).
- Memory: 1967 MB total, 117 MB free, 1346 MB buff/cache, swap 1442 / 4095 MB used.
- `YTDLP_PROXY_URL` is set in `.env.production`.
- `OLD_SHA=d5ff92f08d098dd6e8438c4fedc3395b49e14c02` (see caveat below).

## Caveat on OLD_SHA

The containers are 3 weeks old, but `d5ff92f` is the latest commit in the dev repo
("feat: final ready for 0002"). If `/var/lib/amari-deploy/current-release` does not
exist, the value came from `git rev-parse HEAD` on the droplet checkout, which may
not be the running release. The `:pre-0002` image tags from step 1.2 are the real
rollback target; `OLD_SHA` only labels `AMARI_RELEASE_SHA`.
