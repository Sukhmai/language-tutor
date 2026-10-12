FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

# goose applies the SQL migrations in db/migrations (see the `migrate` target).
# Pinned here rather than added to go.mod so the app binaries don't pull in
# the goose CLI's dependency tree.
RUN CGO_ENABLED=0 GOOS=linux GOBIN=/out go install github.com/pressly/goose/v3/cmd/goose@v3.27.3

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o /out/api ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/worker ./cmd/worker
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/prepare_welcome ./cmd/prepare_welcome
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/repair_texts ./cmd/repair_texts
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/prune_guests ./db/seed/prune_guests


FROM alpine:3.21 AS base
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app


FROM base AS api
COPY --from=builder /out/api .
EXPOSE 8080
CMD ["./api"]


FROM base AS worker
# yt-dlp fetches YouTube captions and audio for the "youtube" text source
# (see internal/youtube). Installed via pip rather than Alpine's apk package,
# which pins an old release -- YouTube's anti-bot/client-versioning churns
# fast enough that a stale yt-dlp reliably breaks transcript fetching (this
# is exactly what happened during development), so this stays on latest.
# bgutil-ytdlp-pot-provider is the yt-dlp plugin half of the PO-token
# sidecar (see internal/youtube and the pot-provider service in
# docker-compose.production.yml). Its version must match the sidecar image
# tag. Inert unless YTDLP_POT_PROVIDER_URL is set, so local dev is unchanged.
# yt-dlp needs a JavaScript runtime to solve YouTube's player challenge;
# without one it warns that extraction is deprecated and drops formats.
# Alpine 3.21's deno (2.0.x) is below yt-dlp's 2.3 minimum, so node is used
# instead and enabled via --js-runtimes node in internal/youtube. The
# [default] extra pulls in yt-dlp-ejs, the solver scripts the runtime runs.
# ffmpeg decodes the downloaded audio to PCM for waveform peak generation
# (see internal/text/waveform.go).
RUN apk add --no-cache python3 py3-pip ffmpeg nodejs && \
    pip install --no-cache-dir --break-system-packages --root-user-action=ignore \
        "yt-dlp[default]" bgutil-ytdlp-pot-provider==2.0.0
COPY --from=builder /out/worker .
CMD ["./worker"]


# One-off schema migrations. DATABASE_URL comes from the container env (not
# an arg) so overriding the command with just a subcommand (e.g.
# `run migrate status`) still works.
FROM base AS migrate
COPY --from=builder /out/goose .
COPY db/migrations ./db/migrations
ENTRYPOINT ["sh", "-c", "exec ./goose -dir db/migrations postgres \"$DATABASE_URL\" \"$@\"", "--"]
CMD ["up"]


# One-off operational commands that need production services but aren't
# long-running services (see DEPLOY.md and docs/production-maintenance.md).
# Based on the worker stage because prepare_welcome downloads the welcome
# recording the same way the worker does (yt-dlp + ffmpeg).
FROM worker AS tools
COPY --from=builder /out/prepare_welcome .
COPY --from=builder /out/repair_texts /out/prune_guests ./
ENTRYPOINT ["./prepare_welcome"]
