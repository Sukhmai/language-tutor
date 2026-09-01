# Private R2 audio setup

The worker persists the downloaded source audio in the private bucket named by
`R2_BUCKET_NAME`. The API creates a ten-minute S3 presigned `GET` URL only after it
has checked that the current user owns the text and requested token range.

Set these values in the API and worker environments:

```text
R2_ACCOUNT_ID=
R2_ENDPOINT= # optional alternative: https://<account-id>.r2.cloudflarestorage.com
R2_ACCESS_KEY_ID=
R2_SECRET_ACCESS_KEY=
R2_BUCKET_NAME=language-tutor-media
```

Give the R2 API token access only to this bucket: object read is required by
the API and object write is required by the worker. Keep the bucket private.

`R2_PUBLIC_URL` is intentionally not used by this pipeline. It is appropriate
for public assets, but is not R2's authenticated S3 endpoint for private
uploads or presigned playback.

Because playback uses a direct presigned R2 URL, configure bucket CORS for the
frontend origin and range requests. Replace the example origin before applying
it through R2's S3-compatible `PutBucketCors` API or dashboard:

```json
[
  {
    "AllowedOrigins": ["https://app.example.com"],
    "AllowedMethods": ["GET", "HEAD"],
    "AllowedHeaders": ["Range"],
    "ExposeHeaders": ["Accept-Ranges", "Content-Length", "Content-Range", "ETag"],
    "MaxAgeSeconds": 3600
  }
]
```

For local development, add the local frontend origin. Without R2 credentials,
the worker retains the existing caption fallback and no audio-playback URL is
available.

## Transient shadowing recordings

`AssessShadowing` writes the learner's recording to the same bucket under the
`shadow/` prefix so the async prosody worker can read it back. The worker
deletes the object as soon as it has scored rhythm and intonation, and NULLs
`pronunciation_attempts.audio_storage_key`. These objects are never served to a
client. Configure a bucket lifecycle rule to expire anything under `shadow/`
after ~1 day as a backstop for a worker that never runs (e.g. Redis lost the
job). No CORS change is needed: the recording is POSTed to the SvelteKit BFF,
not to R2 directly.
