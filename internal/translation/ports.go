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

// Store keeps jobs across restarts, in the order they were added. A job is
// finished once FinishedAt is set; until then no other unfinished job may
// have the same path.
type Store interface {
	// Unfinished returns the queued and running jobs, first in line first.
	Unfinished(ctx context.Context) ([]Job, error)
	// PendingRescans returns the jobs whose rescan is pending, oldest first.
	PendingRescans(ctx context.Context) ([]Job, error)
	// Insert adds a job at the end of the queue.
	Insert(ctx context.Context, j Job) error
	// Update saves every field of the job with j.ID, which keeps its place
	// in the queue. It does nothing if the job was deleted.
	Update(ctx context.Context, j Job) error
	Get(ctx context.Context, id string) (j Job, found bool, err error)
	// Finished returns a page of the finished jobs, latest first, and how
	// many there are in total.
	Finished(ctx context.Context, limit, offset int) (jobs []Job, total int, err error)
	// DeleteFinished deletes a job, unless it is unfinished or unknown.
	DeleteFinished(ctx context.Context, id string) (deleted bool, err error)
	// DeleteAllFinished returns how many jobs it deleted.
	DeleteAllFinished(ctx context.Context) (int, error)
}
