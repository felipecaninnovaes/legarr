// Package ffmpeg implements translation.Prober with the ffprobe and ffmpeg
// command-line tools.
package ffmpeg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/felipecaninnovaes/legarr/internal/translation"
)

// ErrNotInstalled means ffprobe or ffmpeg is not in PATH.
var ErrNotInstalled = errors.New("not installed")

// Prober runs the binaries named FFprobe and FFmpeg (looked up in PATH).
type Prober struct {
	FFprobe string
	FFmpeg  string
	// MaxOutput bounds an extracted track, in bytes.
	MaxOutput int64
}

// New returns a Prober using "ffprobe" and "ffmpeg" from PATH.
func New() *Prober {
	return &Prober{FFprobe: "ffprobe", FFmpeg: "ffmpeg", MaxOutput: translation.MaxSourceBytes}
}

// Tracks lists the subtitle streams of video.
func (p *Prober) Tracks(ctx context.Context, video string) ([]translation.Track, error) {
	out, err := run(ctx, p.FFprobe, 0,
		"-v", "error",
		"-select_streams", "s",
		"-show_entries", "stream=index,codec_name:stream_disposition=forced,hearing_impaired:stream_tags=language,title",
		"-of", "json",
		"file:"+video)
	if err != nil {
		return nil, err
	}
	return parseStreams(out)
}

// Extract returns the track in its original format (SRT or ASS).
func (p *Prober) Extract(ctx context.Context, video string, t translation.Track) ([]byte, error) {
	args, err := extractArgs(video, t)
	if err != nil {
		return nil, err
	}
	return run(ctx, p.FFmpeg, p.MaxOutput, args...)
}

func extractArgs(video string, t translation.Track) ([]string, error) {
	var format string
	switch strings.ToLower(t.Codec) {
	case "subrip", "srt":
		format = "srt"
	case "ass", "ssa":
		format = "ass"
	default:
		return nil, fmt.Errorf("cannot extract %s track %d as text", t.Codec, t.Index)
	}
	// "file:" keeps names such as "-x.mkv" or "concat:..." from being read as
	// options or protocols.
	return []string{
		"-nostdin", "-v", "error",
		"-i", "file:" + video,
		"-map", "0:" + strconv.Itoa(t.Index),
		"-c:s", "copy", "-f", format, "pipe:1",
	}, nil
}

func parseStreams(data []byte) ([]translation.Track, error) {
	var out struct {
		Streams []struct {
			Index       int    `json:"index"`
			CodecName   string `json:"codec_name"`
			Disposition struct {
				Forced          int `json:"forced"`
				HearingImpaired int `json:"hearing_impaired"`
			} `json:"disposition"`
			Tags struct {
				Language string `json:"language"`
				Title    string `json:"title"`
			} `json:"tags"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parse ffprobe output: %w", err)
	}
	tracks := make([]translation.Track, 0, len(out.Streams))
	for _, s := range out.Streams {
		tracks = append(tracks, translation.Track{
			Index:           s.Index,
			Codec:           s.CodecName,
			Language:        s.Tags.Language,
			Title:           s.Tags.Title,
			Forced:          s.Disposition.Forced == 1,
			HearingImpaired: s.Disposition.HearingImpaired == 1,
		})
	}
	return tracks, nil
}

// errTooLarge stops a command whose output exceeds its limit.
var errTooLarge = errors.New("output too large")

// limitedBuffer fails writes past limit bytes (0 means no limit). The buffer
// is not embedded: its ReadFrom would let io.Copy bypass Write.
type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int64
	exceeded bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit > 0 && int64(b.buf.Len()+len(p)) > b.limit {
		b.exceeded = true
		return 0, errTooLarge
	}
	return b.buf.Write(p)
}

// run executes bin with args (no shell) and returns its stdout, failing if
// it exceeds limit bytes (0 means no limit).
func run(ctx context.Context, bin string, limit int64, args ...string) ([]byte, error) {
	stdout := &limitedBuffer{limit: limit}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // fixed binaries, arguments passed separately
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	if err := cmd.Run(); err != nil {
		// Not errors.Is(err, errTooLarge): Run prefers the exit status, and
		// a command that loses its reader usually fails.
		if stdout.exceeded {
			return nil, fmt.Errorf("%s output is larger than %d bytes", bin, limit)
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%s %w (install ffmpeg)", bin, ErrNotInstalled)
		}
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 500 {
			msg = msg[len(msg)-500:]
		}
		return nil, fmt.Errorf("%s failed: %w: %s", bin, err, msg)
	}
	return stdout.buf.Bytes(), nil
}
