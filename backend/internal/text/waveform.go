package text

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// waveformPeakHz is the resolution of the stored amplitude envelope: 10 buckets
// per second keeps a lesson-length clip to a few KB while staying dense enough
// to read as a waveform in the narrow Listen card.
const waveformPeakHz = 10

// waveformSampleRate is the PCM rate ffmpeg decodes to. It only has to be high
// enough that each 1/waveformPeakHz bucket still covers many samples; 8 kHz
// mono is ample for an amplitude envelope and keeps the decode cheap.
const waveformSampleRate = 8000

// computeWaveformPeaks decodes the audio file at localPath to mono s16 PCM with
// ffmpeg and reduces it to one uint8 amplitude peak (0..255) per
// 1/waveformPeakHz-second bucket.
//
// ffmpeg is a shell-out for the same reason yt-dlp is (see internal/youtube):
// the libav CGo bindings would break the CGO_ENABLED=0 static build, and no
// pure-Go decoder covers the Opus-in-WebM / AAC-in-M4A audio-only streams
// yt-dlp stores untouched.
//
// Best-effort by contract: every error is returned for the caller to log and
// move on. A missing waveform never blocks ingestion or playback -- the client
// falls back to a flat bar row.
func computeWaveformPeaks(ctx context.Context, localPath string) ([]byte, int32, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-nostdin",
		"-i", localPath,
		"-ac", "1",
		"-ar", strconv.Itoa(waveformSampleRate),
		"-f", "s16le",
		"-",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pcm, err := cmd.Output()
	if err != nil {
		return nil, 0, fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if len(pcm) < 2 {
		return nil, 0, fmt.Errorf("ffmpeg produced no audio samples")
	}

	samplesPerBucket := waveformSampleRate / waveformPeakHz
	nBuckets := (len(pcm)/2 + samplesPerBucket - 1) / samplesPerBucket
	peaks := make([]byte, 0, nBuckets)

	var bucketMax int32
	inBucket := 0
	for i := 0; i+1 < len(pcm); i += 2 {
		s := int32(int16(binary.LittleEndian.Uint16(pcm[i : i+2])))
		if s < 0 {
			s = -s
		}
		if s > bucketMax {
			bucketMax = s
		}
		if inBucket++; inBucket >= samplesPerBucket {
			peaks = append(peaks, byte(min(bucketMax>>7, 255)))
			bucketMax, inBucket = 0, 0
		}
	}
	if inBucket > 0 {
		peaks = append(peaks, byte(min(bucketMax>>7, 255)))
	}
	return peaks, waveformPeakHz, nil
}
