package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/translation"
)

// maxRequestBody bounds POST /api/translations bodies.
const maxRequestBody = 4 << 10

// Translations is the job service behind /api/translations.
type Translations interface {
	Submit(ctx context.Context, path string) (job translation.Job, created bool, err error)
	SubmitTriggered(ctx context.Context, path string, t translation.Trigger) (job translation.Job, created bool, err error)
	Get(ctx context.Context, id string) (job translation.Job, found bool, err error)
}

type translationsHandler struct {
	svc     Translations
	missing []string
}

type sourceResponse struct {
	Language string           `json:"language"`
	Kind     translation.Kind `json:"kind"`
	File     string           `json:"file,omitempty"`
	Track    *int             `json:"track,omitempty"`
}

type jobResponse struct {
	ID             string             `json:"id"`
	Status         translation.Status `json:"status"`
	Path           string             `json:"path"`
	Reason         string             `json:"reason,omitempty"`
	Output         string             `json:"output,omitempty"`
	Source         *sourceResponse    `json:"source,omitempty"`
	TranslatedCues *int               `json:"translated_cues,omitempty"`
	TotalCues      *int               `json:"total_cues,omitempty"`
	CreatedAt      time.Time          `json:"created_at"`
	FinishedAt     *time.Time         `json:"finished_at"`
	Trigger        *triggerResponse   `json:"trigger,omitempty"`
	Rescan         *rescanResponse    `json:"rescan,omitempty"`
}

// triggerResponse and rescanResponse only appear on webhook jobs (R11).
type triggerResponse struct {
	Instance string `json:"instance"`
	Event    string `json:"event"`
	SeriesID *int   `json:"series_id,omitempty"`
	MovieID  *int   `json:"movie_id,omitempty"`
}

type rescanResponse struct {
	Status translation.RescanStatus `json:"status"`
	Reason string                   `json:"reason,omitempty"`
}

func newJobResponse(j translation.Job) jobResponse {
	r := jobResponse{
		ID:        j.ID,
		Status:    j.Status,
		Path:      j.Path,
		Reason:    j.Reason,
		Output:    j.Output,
		CreatedAt: j.CreatedAt,
	}
	if s := j.Source; s != nil {
		r.Source = &sourceResponse{Language: s.Language, Kind: s.Kind, File: s.File}
		if s.Kind == translation.KindEmbedded {
			track := s.Track
			r.Source.Track = &track
		}
	}
	if j.TotalCues > 0 {
		done, total := j.TranslatedCues, j.TotalCues
		r.TranslatedCues, r.TotalCues = &done, &total
	}
	if !j.FinishedAt.IsZero() {
		finished := j.FinishedAt
		r.FinishedAt = &finished
	}
	if t := j.Trigger; t != nil {
		r.Trigger = &triggerResponse{Instance: t.Instance, Event: t.Event}
		if id := t.ItemID; id != 0 && t.Kind == translation.TriggerMovie {
			r.Trigger.MovieID = &id
		} else if id != 0 {
			r.Trigger.SeriesID = &id
		}
	}
	if rs := j.Rescan; rs != nil {
		r.Rescan = &rescanResponse{Status: rs.Status, Reason: rs.Reason}
	}
	return r
}

// available answers 503 and returns false while legarr is unconfigured.
func (h translationsHandler) available(w http.ResponseWriter) bool {
	if len(h.missing) == 0 && h.svc != nil {
		return true
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{
		"error":   "legarr is not configured: fill in the missing settings in config.yaml and restart",
		"missing": h.missing,
	})
	return false
}

// create handles POST /api/translations {"path": "/abs/video.mkv"} (R10).
func (h translationsHandler) create(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	// Browsers send text/plain and form bodies cross-site without a CORS
	// preflight; requiring JSON keeps other sites from queuing jobs.
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "request body too large")
		return
	}
	var req struct {
		Path *string `json:"path"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&req); err != nil || dec.More() {
		writeError(w, http.StatusBadRequest, `body must be a JSON object such as {"path": "/media/video.mkv"}`)
		return
	}
	if req.Path == nil || *req.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}

	job, created, err := h.svc.Submit(r.Context(), *req.Path)
	writeSubmitted(w, job, created, err)
}

// writeSubmitted answers a Submit: 202 for a new job, 200 for an existing
// one, 400 for an invalid path, 500 if the job could not be saved.
func writeSubmitted(w http.ResponseWriter, job translation.Job, created bool, err error) {
	switch {
	case errors.Is(err, translation.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		slog.Error("submit translation", "err", err)
		writeError(w, http.StatusInternalServerError, "could not queue the translation")
	case created:
		writeJSON(w, http.StatusAccepted, newJobResponse(job))
	default:
		writeJSON(w, http.StatusOK, newJobResponse(job))
	}
}

// get handles GET /api/translations/{id} (R11).
func (h translationsHandler) get(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	job, found, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		slog.Error("read translation", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the translation")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "translation not found")
		return
	}
	writeJSON(w, http.StatusOK, newJobResponse(job))
}
