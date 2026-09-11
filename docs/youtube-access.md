# YouTube access from production

How the worker gets captions and audio for submitted YouTube videos when it
runs on a cloud IP, why that's hard, and the runbook for when it breaks.

## The constraint

YouTube has no sanctioned way to fetch captions or audio for videos you
don't own — the Data API's `captions.download` only works on your own
uploads. Everything below is therefore a position in an arms race between
YouTube's anti-bot systems and yt-dlp's maintainers, and the choice is about
durability and who does the maintenance, not about finding a "correct"
answer.

The specific failure: from any cloud-provider IP (DigitalOcean, AWS, GCP,
Hetzner…), every yt-dlp player client gets

```
ERROR: [youtube] <id>: Sign in to confirm you're not a bot.
```

at the player-response stage, for captions and audio alike. The same code
works from a home IP, which is why it never showed up in development.
Verified on the amari droplet on 2026-09-11 across `web_embedded`, `tv`,
`mweb`, `android`, `ios`, and `web_safari`.

## What's built

All of it lives in `backend/internal/youtube` and is switched on by env vars
read in `NewClient()`. Unset = plain yt-dlp, which is what local dev uses.

| Env var | yt-dlp flag | Layer |
|---|---|---|
| `YTDLP_PROXY_URL` | `--proxy …` | Residential proxy for yt-dlp traffic only. **The one in use.** |
| `YTDLP_COOKIES_FILE` | `--cookies …` | Throwaway Google account session. Off. |
| `YTDLP_POT_PROVIDER_URL` | `--extractor-args youtubepot-bgutilhttp:base_url=…` | PO-token sidecar (`pot-provider` in `docker-compose.production.yml`, behind the `pot` profile; plugin pinned in `backend/Dockerfile`). Off. |

The worker image also ships node as yt-dlp's JS runtime (`--js-runtimes
node`, always on) and `yt-dlp[default]` for the challenge-solver scripts;
without those yt-dlp warns that extraction is deprecated and drops formats.

The PO-token sidecar alone did **not** clear the bot check on the droplet
(tested 2026-09-11), and from a residential IP plain yt-dlp works — the
code pins `player_client=web_embedded`, whose streams don't require a GVS
token. So the sidecar isn't running. It stays defined so that if YouTube
starts demanding tokens on that client, enabling it is
`docker compose -f docker-compose.production.yml --profile pot up -d pot-provider`
plus `YTDLP_POT_PROVIDER_URL=http://pot-provider:4416`, no rebuild. Keep the
plugin pin in `backend/Dockerfile` and the image tag in the compose file on
the same version.

## Options, ranked

| | Durability | Cost | Ops burden |
|---|---|---|---|
| **Residential proxy** | Highest available | ~$5–15/mo | Near zero — a vendor fights the arms race |
| **Cookies (+ PO sidecar)** | Weeks–months per refresh | $0 | Manual refresh; the account can get flagged, and Google may demand a phone number at signup — never link a real one |
| **Home fetch worker** | Very high (real residential IP) | $0 | Your home uptime is in the critical path |
| Transcript-API vendor | High | Per request | Captions only; loses the AssemblyAI diarized path |
| Move hosts / rotate IPs | Low | — | Whack-a-mole |

**Current state:** residential proxy only. Cookies were considered for the
first deploy and rejected — Google demanded a phone number at throwaway
signup, and phone-linked accounts share flagging risk with the real one.
Bandwidth is tiny — a 20-minute video is ~20 MB of audio, so 100 videos a
month is ~2 GB, the smallest tier at any vendor (Webshare, IPRoyal, Bright
Data, …). Wiring is one env var: `YTDLP_PROXY_URL=http://user:pass@host:port`
(or `socks5://…`) in `.env.production`, then `docker compose … up -d worker`.

If the proxy alone ever stops clearing the bot check, the layers stack:
add the sidecar first (no account needed), cookies last.

**The home-worker option** is worth knowing about because the architecture
already supports it: the worker is a separate binary consuming Asynq queues
from Redis, so a second worker on a home machine (over Tailscale) consuming
only `text:fetch_transcript` gets a residential IP for free, and Asynq
queues jobs while it's offline. Delayed, not failed. Good for a solo
project; not something to rely on once users expect videos in minutes. It
would need a queue-name split in the worker config; not built.

## Runbook: cookies (fallback, not in use)

Only if proxy + sidecar stop being enough.

1. **Throwaway Google account.** Never a real one — accounts used this way
   sometimes get flagged. One account per deployment is plenty.
2. **Export cookies from a clean session.** Open a fresh incognito window,
   sign into YouTube with the throwaway account, play any video once, then
   export cookies from *that window* in Netscape format (the "Get cookies.txt
   LOCALLY" extension does this). **Close the window without logging out** —
   logging out invalidates the session server-side, and so does signing the
   account in somewhere else later.
3. **Ship it:** `scp cookies.txt root@<droplet>:/opt/amari/ytdlp-cookies.txt`
   and `chmod 600` it there. It's a session credential; keep it out of git.
4. **Mount + enable** (first time only): uncomment the `volumes` block on the
   `worker` service in `docker-compose.production.yml` and set
   `YTDLP_COOKIES_FILE=/run/ytdlp-cookies.txt` in `.env.production`.
5. **Apply:** `docker compose -f docker-compose.production.yml up -d worker`.
   No rebuild — the code already reads the var. Do this on every refresh
   too: a bind-mounted file tracks the inode, so if the new file was written
   via rename the container keeps seeing the old one until it's recreated.
6. **Verify** from the droplet:

   ```bash
   docker exec amari-worker-1 yt-dlp --skip-download -q --print title \
     --js-runtimes node \
     --cookies /run/ytdlp-cookies.txt \
     --extractor-args youtubepot-bgutilhttp:base_url=http://pot-provider:4416 \
     https://www.youtube.com/watch?v=<any video id>
   ```

   (Add `--proxy` with the production value too, so the test matches what
   the worker does.) A title means it works. The bot-check error means the
   cookies are stale or the export didn't capture the login (check the file
   has `LOGIN_INFO` and `SID` rows).

Then resubmit any videos that failed while it was broken — their jobs have
exhausted Asynq retries and sit in the dead-task set.

## Runbook: yt-dlp itself broke

The other way this fails is YouTube changing something yt-dlp hasn't caught
up with yet. Symptoms are different errors than the bot check (missing
formats, signature/`nsig` failures, "unable to extract"). The worker image
installs yt-dlp unpinned for exactly this reason: `docker compose … build
--no-cache worker && up -d worker` picks up the latest release. If the
sidecar needs bumping too, change the plugin pin and image tag together.

## Monitoring

The PostHog **Activation and content** dashboard's "Failures by stage" tile
(`video processing failed` broken down by `stage`) is the alarm. A spike in
`text:fetch_transcript` means one of the layers expired; nothing else in the
pipeline produces that stage. There's no automated alert on it yet.
