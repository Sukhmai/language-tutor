FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o /out/api ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/worker ./cmd/worker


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
# ffmpeg decodes the downloaded audio to PCM for waveform peak generation
# (see internal/text/waveform.go).
RUN apk add --no-cache python3 py3-pip ffmpeg && \
    pip install --no-cache-dir --break-system-packages --root-user-action=ignore yt-dlp
COPY --from=builder /out/worker .
CMD ["./worker"]
