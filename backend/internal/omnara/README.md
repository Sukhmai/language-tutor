# Omnara setup — "Ask a tutor"

The selection ribbon's **Ask** mode is backed by one Omnara agent per
phrase-ask conversation. This package is the REST client; the Connect handler
is `internal/api/ask.go` and the SSE relay is `internal/api/ask_stream.go`.

Omnara is only reached from the Go API process. The org token never goes to the
BFF or the browser; the browser holds an opaque, signed `conversation_token`
(see `internal/ask/token.go`).

## One-time provisioning

Do this once per environment (dev, prod). It produces four env values.

1. **Token.** In the Omnara dashboard → *API Tokens* → create an
   **Organization** key (`omnara_org_v1_…`). This is `OMNARA_TOKEN`.

   Note: an org key is a service account, not a user, so
   `GET /v1/me` returns **403 forbidden** with it — that is expected and does
   *not* mean the key is bad. `401 unauthorized` would mean a bad key. Verify
   an org key with an org-scoped call instead:
   `curl "$OMNARA_API/orgs/$OMNARA_ORG_ID/projects" -H "Authorization: Bearer $OMNARA_TOKEN"`.

2. **Org + project ids.** Run `npx omnara whoami` (uses a personal CLI login)
   to see your org id, or read it from the dashboard URL. Then list projects
   with the curl above; the org ships with a "Default" project you can reuse.
   → `OMNARA_ORG_ID`, `OMNARA_PROJECT_ID`.

3. **Model provider.** New orgs come with `omnara-openrouter` already
   configured and a set of models granted to the Default project, including
   `anthropic/claude-sonnet-5` — no extra setup needed. (To use your own
   Anthropic key instead, add a provider under dashboard → org → Models.)

4. **Agent config.** Upload `tutor-agent.yaml` (in this directory):
   ```
   jq -n --rawfile src tutor-agent.yaml '{source:$src, source_format:"yaml"}' |
   curl "$OMNARA_API/orgs/$OMNARA_ORG_ID/projects/$OMNARA_PROJECT_ID/agent-configs" \
     -H "Authorization: Bearer $OMNARA_TOKEN" -H "Content-Type: application/json" -d @-
   ```
   Re-uploading the same YAML is idempotent (returns the same id).
   Capture the returned `acfg_…` id → `OMNARA_AGENT_CONFIG`.

The config is **language-agnostic**: the study language and explanation
language are passed per conversation inside the `CONTEXT` block that
`internal/ask.BuildContextBlock` assembles, not baked into the instructions.

## Wire format (verified 2026-09-09 against Omnara Cloud)

- `POST /orgs/{org}/projects/{proj}/agents` — body `{config,name,message}`,
  returns `{"agent":{"id":"agt_…"}, ...}` (201 new, 200 idempotent replay).
- `POST …/agents/{id}/inputs` — body `{content_blocks:[{type:"text",text}],
  delivery_mode:"queued"}`, returns 201.
- `GET …/agents/{id}/events/stream?stream_deltas=true[&after_sequence=N]` —
  `text/event-stream`, `id:`/`event:`/`data:` frames, `:` comment heartbeats.
  Frame types: `agent_input`, `model_output` (both carry `sequence`).
  `model_output.data` = `{"content_blocks":[{"text","type":"text"|"reasoning"}],
  "stop_reason":"end_turn"|"tool_use", ...}` — only `type:"text"` blocks are
  shown to the learner.
- **No `model_output_delta` frames** are emitted on the OpenRouter → Claude
  path even with `stream_deltas=true`; the reply lands as one `model_output`.
  So the UX is "pending, then the whole answer". `events.go`'s `TextDelta`
  stays as tolerant best-effort in case another model path streams.

`archive` (`POST …/agents/{id}/archive`) takes **no** request body. Not called
from Go — conversations are ephemeral and left to Omnara's own cleanup.
