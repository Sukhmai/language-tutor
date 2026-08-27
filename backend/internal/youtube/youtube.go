// Package youtube fetches transcripts for YouTube videos, feeding the
// text-submission pipeline's "youtube" source. Extraction shells out to the
// yt-dlp binary rather than reimplementing YouTube's undocumented internals
// in Go -- yt-dlp's community actively tracks and patches YouTube's
// anti-bot/client-versioning changes (this is a real, fast-moving arms
// race: see the "unresolveable API drift" note below), which is a
// maintenance burden this codebase shouldn't take on itself.
//
// Known limitation: as of writing, plain yt-dlp (no PO-Token provider
// sidecar) is sufficient -- YouTube's PO-Token enforcement for the "subs"
// context does not yet block every client yt-dlp falls back to. If YouTube
// tightens this further, transcript fetches may start failing across the
// board; the fix at that point is adding a PO-Token-provider sidecar
// (e.g. bgutil-ytdlp-pot-provider), not something to build in Go.
package youtube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	ErrNotYouTubeURL = errors.New("not a youtube url")

	videoIDPattern      = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	playerClientPattern = regexp.MustCompile(`Downloading ([[:alnum:]_ -]+) player API JSON`)
	siteDelayPattern    = regexp.MustCompile(`Sleeping ([0-9.]+ seconds) as required by the site`)
)

// ExtractVideoID validates that rawURL points at youtube.com/youtu.be and
// extracts its video ID. Non-YouTube URLs are rejected explicitly rather
// than silently falling through to the pipeline.
func ExtractVideoID(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse url: %w", err)
	}

	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	switch host {
	case "youtube.com", "m.youtube.com":
		if id := u.Query().Get("v"); videoIDPattern.MatchString(id) {
			return id, nil
		}
		for _, prefix := range []string{"/shorts/", "/embed/", "/live/"} {
			if rest, ok := strings.CutPrefix(u.Path, prefix); ok {
				id, _, _ := strings.Cut(rest, "/")
				if videoIDPattern.MatchString(id) {
					return id, nil
				}
			}
		}
	case "youtu.be":
		id, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
		if videoIDPattern.MatchString(id) {
			return id, nil
		}
	default:
		return "", ErrNotYouTubeURL
	}

	return "", fmt.Errorf("could not extract video id from %q", rawURL)
}

// FetchTitle returns the title published for a YouTube video. The oEmbed
// endpoint is used instead of yt-dlp so the API can resolve metadata without
// carrying the worker's command-line dependency.
func FetchTitle(ctx context.Context, rawURL string) (string, error) {
	if _, err := ExtractVideoID(rawURL); err != nil {
		return "", err
	}

	query := url.Values{}
	query.Set("url", rawURL)
	query.Set("format", "json")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.youtube.com/oembed?"+query.Encode(), nil)
	if err != nil {
		return "", fmt.Errorf("create title request: %w", err)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("fetch title: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("fetch title: youtube returned %s", response.Status)
	}

	var metadata struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&metadata); err != nil {
		return "", fmt.Errorf("decode title response: %w", err)
	}
	if title := strings.TrimSpace(metadata.Title); title != "" {
		return title, nil
	}
	return "", errors.New("youtube title is empty")
}

// Client fetches YouTube video transcripts by shelling out to yt-dlp.
type Client struct {
	// YtDlpPath is the yt-dlp executable to invoke. Defaults to "yt-dlp"
	// resolved via PATH.
	YtDlpPath string

	// Timeout bounds a single yt-dlp invocation. Defaults to 60s.
	Timeout time.Duration
}

// Audio is a downloaded YouTube audio stream. Call Cleanup once the caller
// has uploaded it to its transcription provider.
type Audio struct {
	Path              string
	YtDlpPath         string
	YtDlpVersion      string
	PlayerClient      string
	SiteRequiredDelay string
}

func (a *Audio) Cleanup() error {
	return os.RemoveAll(filepath.Dir(a.Path))
}

func NewClient() *Client {
	return &Client{}
}

// FetchTranscript downloads the transcript for videoID and flattens it into
// plain text (the analyzer expects prose, not timestamped captions). It
// first tries the requested lang, then falls back to "en" -- not every
// video has a caption track in the requested language.
func (c *Client) FetchTranscript(ctx context.Context, videoID, lang string) (string, error) {
	if lang == "" {
		lang = "en"
	}

	text, err := c.fetchTranscript(ctx, videoID, lang)
	if err != nil && lang != "en" {
		text, err = c.fetchTranscript(ctx, videoID, "en")
	}
	return text, err
}

// DownloadAudio downloads the best available audio-only stream. Unlike
// FetchTranscript this deliberately does not invoke ffmpeg: the original
// m4a/webm stream is accepted by transcription providers and avoids adding a
// media-transcoding dependency to the worker image.
func (c *Client) DownloadAudio(ctx context.Context, videoID string) (*Audio, error) {
	tmpDir, err := os.MkdirTemp("", "yt-audio-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	outputTemplate := filepath.Join(tmpDir, "audio.%(ext)s")
	videoURL := "https://www.youtube.com/watch?v=" + videoID
	ytDlpPath, version := c.ytDlpInfo(ctx)
	cmd := exec.CommandContext(ctx, ytDlpPath,
		"--no-playlist",
		// web_embedded is currently a YouTube client whose media streams do
		// not require a GVS PO token. yt-dlp honors any server-required delay
		// itself; do not add a fixed sleep around this invocation.
		"--extractor-args", "youtube:player_client=web_embedded",
		// M4A/AAC is seekable in every browser we support, including Safari.
		// Keep a best-audio fallback for sources that do not expose an M4A
		// rendition; a later media-transcode stage can normalize those if the
		// product adds a strict cross-browser playback requirement.
		"--format", "bestaudio[ext=m4a]/bestaudio[acodec*=mp4a]/bestaudio/best",
		"--no-warnings",
		"-o", outputTemplate,
		videoURL,
	)
	// yt-dlp writes player-client selection to stdout and errors to stderr.
	// Capture both to extract only safe operational metadata; never log the
	// full output because it can contain signed Google Video URLs.
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, fmt.Errorf("yt-dlp audio (path=%q version=%q client=%q site_required_delay=%q): %w: %s", ytDlpPath, version, playerClient(output.String()), siteRequiredDelay(output.String()), err, safeYtDlpError(output.String()))
	}

	matches, err := filepath.Glob(filepath.Join(tmpDir, "audio.*"))
	if err != nil || len(matches) != 1 {
		_ = os.RemoveAll(tmpDir)
		if err != nil {
			return nil, fmt.Errorf("glob downloaded audio: %w", err)
		}
		return nil, fmt.Errorf("no audio downloaded for video %q", videoID)
	}
	return &Audio{Path: matches[0], YtDlpPath: ytDlpPath, YtDlpVersion: version, PlayerClient: playerClient(output.String()), SiteRequiredDelay: siteRequiredDelay(output.String())}, nil
}

func (c *Client) ytDlpInfo(ctx context.Context) (path, version string) {
	path = c.ytDlpPath()
	if resolved, err := exec.LookPath(path); err == nil {
		path = resolved
	}
	versionCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(versionCtx, path, "--version").Output()
	if err != nil {
		return path, "unknown"
	}
	return path, strings.TrimSpace(string(output))
}

func playerClient(output string) string {
	matches := playerClientPattern.FindStringSubmatch(output)
	if len(matches) != 2 {
		return "unknown"
	}
	return strings.TrimSpace(matches[1])
}

func siteRequiredDelay(output string) string {
	matches := siteDelayPattern.FindStringSubmatch(output)
	if len(matches) != 2 {
		return "none"
	}
	return matches[1]
}

func safeYtDlpError(output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ERROR:") {
			return line
		}
	}
	return "yt-dlp failed without an error line"
}

func (c *Client) fetchTranscript(ctx context.Context, videoID, lang string) (string, error) {
	tmpDir, err := os.MkdirTemp("", "yt-transcript-*")
	if err != nil {
		return "", fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	outputTemplate := filepath.Join(tmpDir, "transcript")
	videoURL := "https://www.youtube.com/watch?v=" + videoID

	cmd := exec.CommandContext(ctx, c.ytDlpPath(),
		"--skip-download",
		"--write-auto-sub",
		"--write-sub",
		"--sub-lang", lang,
		"--sub-format", "json3",
		"--no-warnings",
		"-o", outputTemplate,
		videoURL,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("yt-dlp: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	matches, err := filepath.Glob(outputTemplate + "*.json3")
	if err != nil {
		return "", fmt.Errorf("glob subtitle files: %w", err)
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("no %q subtitles available for video %q", lang, videoID)
	}

	data, err := os.ReadFile(matches[0])
	if err != nil {
		return "", fmt.Errorf("read subtitle file: %w", err)
	}

	text, err := parseJSON3(data)
	if err != nil {
		return "", fmt.Errorf("parse subtitle file: %w", err)
	}
	if text == "" {
		return "", errors.New("empty transcript")
	}
	return text, nil
}

func (c *Client) ytDlpPath() string {
	if c.YtDlpPath != "" {
		return c.YtDlpPath
	}
	return "yt-dlp"
}

// json3Doc is yt-dlp's --sub-format json3 shape: a flat, time-ordered event
// list where each event carries plain (non-cascading) text segments --
// unlike vtt, which repeats growing prefixes of each line for live-caption
// styling and would need its own dedup pass.
type json3Doc struct {
	Events []struct {
		Segs []struct {
			UTF8 string `json:"utf8"`
		} `json:"segs"`
	} `json:"events"`
}

func parseJSON3(data []byte) (string, error) {
	var doc json3Doc
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", err
	}

	var sb strings.Builder
	for _, ev := range doc.Events {
		for _, seg := range ev.Segs {
			sb.WriteString(seg.UTF8)
		}
	}

	return strings.Join(strings.Fields(sb.String()), " "), nil
}
