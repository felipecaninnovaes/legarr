// Package translation is the legarr core: it decides whether a video lacks a
// Portuguese subtitle, picks the best source subtitle, translates it in
// batches and writes <video>.pt-BR.<ext> next to the video. It depends only
// on the ports declared here; adapters live in other packages.
package translation

import "context"

// Track is a subtitle stream embedded in a video file.
type Track struct {
	Index           int    // stream index, as ffprobe reports it
	Codec           string // codec name, e.g. "subrip", "ass", "hdmv_pgs_subtitle"
	Language        string // language tag, empty if missing
	Title           string
	Forced          bool
	HearingImpaired bool
}

// Prober inspects and extracts embedded subtitle tracks.
type Prober interface {
	Tracks(ctx context.Context, video string) ([]Track, error)
	// Extract returns the track in its original format (SRT or ASS).
	Extract(ctx context.Context, video string, track Track) ([]byte, error)
}

// Rescanner asks the Sonarr or Radarr instance that sent a webhook to
// rescan a series or movie, so it picks up the new subtitle. If an error
// has a Reason() string method, the job shows that reason and the full
// error goes only to the log.
type Rescanner interface {
	Rescan(ctx context.Context, instance string, itemID int) error
}
