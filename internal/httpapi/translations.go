package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/translation"
)

// maxRequestBody bounds POST /api/translations bodies.
const maxRequestBody = 4 << 10

// Page sizes of GET /api/translations.
const (
	defaultPageSize = 50
	maxPageSize     = 200
)

// Translations is the job service behind /api/translations.
type Translations interface {
	Submit(ctx context.Context, path string) (job translation.Job, created bool, err error)
	SubmitTriggered(ctx context.Context, path string, t translation.Trigger) (job translation.Job, created bool, err error)
	Get(ctx context.Context, id string) (job translation.Job, found bool, err error)
	Active(limit, offset int) (jobs []translation.Job, total int)
	Finished(ctx context.Context, limit, offset int) (jobs []translation.Job, total int, err error)
	Cancel(ctx context.Context, id string) (translation.Job, error)
	Retry(ctx context.Context, id string) (job translation.Job, created bool, err error)
	Delete(ctx context.Context, id string) error
	DeleteFinished(ctx context.Context) (int, error)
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

// writeServiceError answers an error of the service. Unexpected ones go to
// the log, and the client only learns that it could not do action.
func writeServiceError(w http.ResponseWriter, action string, err error) {
	switch {
	case errors.Is(err, translation.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, translation.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, translation.ErrFinished), errors.Is(err, translation.ErrActive), errors.Is(err, translation.ErrNotRetryable):
		writeError(w, http.StatusConflict, err.Error())
	default:
		slog.Error("could not "+action, "err", err)
		writeError(w, http.StatusInternalServerError, "could not "+action)
	}
}

// writeSubmitted answers a Submit or Retry: 202 for a new job, 200 for an
// existing one.
func writeSubmitted(w http.ResponseWriter, job translation.Job, created bool, err error) {
	switch {
	case err != nil:
		writeServiceError(w, "queue the translation", err)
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
	if err == nil && !found {
		err = translation.ErrNotFound
	}
	if err != nil {
		writeServiceError(w, "read the translation", err)
		return
	}
	writeJSON(w, http.StatusOK, newJobResponse(job))
}

type listResponse struct {
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
	Total    int           `json:"total"`
	Items    []jobResponse `json:"items"`
}

// list handles GET /api/translations?state=active|finished&page=1&page_size=50.
func (h translationsHandler) list(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	query := r.URL.Query()
	page, ok := intParam(query, "page", 1, math.MaxInt32)
	if !ok {
		writeError(w, http.StatusBadRequest, "page must be a positive integer")
		return
	}
	size, ok := intParam(query, "page_size", defaultPageSize, maxPageSize)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("page_size must be an integer from 1 to %d", maxPageSize))
		return
	}

	var jobs []translation.Job
	var total int
	var err error
	switch offset := (page - 1) * size; query.Get("state") {
	case "active":
		jobs, total = h.svc.Active(size, offset)
	case "finished":
		jobs, total, err = h.svc.Finished(r.Context(), size, offset)
	default:
		writeError(w, http.StatusBadRequest, "state must be active or finished")
		return
	}
	if err != nil {
		writeServiceError(w, "list translations", err)
		return
	}
	resp := listResponse{Page: page, PageSize: size, Total: total, Items: make([]jobResponse, len(jobs))}
	for i, j := range jobs {
		resp.Items[i] = newJobResponse(j)
	}
	writeJSON(w, http.StatusOK, resp)
}

// intParam reads an integer from 1 to limit, or fallback if key is absent.
func intParam(query url.Values, key string, fallback, limit int) (int, bool) {
	if !query.Has(key) {
		return fallback, true
	}
	n, err := strconv.Atoi(query.Get(key))
	return n, err == nil && n >= 1 && n <= limit
}

// cancel handles POST /api/translations/{id}/cancel: 200 if the job is
// already canceled, 202 if it is running and about to end.
func (h translationsHandler) cancel(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	job, err := h.svc.Cancel(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, "cancel the translation", err)
		return
	}
	status := http.StatusOK
	if job.Status != translation.StatusCanceled {
		status = http.StatusAccepted
	}
	writeJSON(w, status, newJobResponse(job))
}

// retry handles POST /api/translations/{id}/retry.
func (h translationsHandler) retry(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	job, created, err := h.svc.Retry(r.Context(), r.PathValue("id"))
	writeSubmitted(w, job, created, err)
}

// remove handles DELETE /api/translations/{id}.
func (h translationsHandler) remove(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		writeServiceError(w, "delete the translation", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clear handles DELETE /api/translations, which empties the history.
func (h translationsHandler) clear(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	n, err := h.svc.DeleteFinished(r.Context())
	if err != nil {
		writeServiceError(w, "clear the history", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}
