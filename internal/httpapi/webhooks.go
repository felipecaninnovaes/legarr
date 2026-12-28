package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"io"
	"mime"
	"net/http"

	"github.com/felipecaninnovaes/legarr/internal/arr"
	"github.com/felipecaninnovaes/legarr/internal/translation"
)

// maxWebhookBody bounds POST /api/webhooks/{name} bodies (R3).
const maxWebhookBody = 1 << 20

// Instance is a Sonarr or Radarr allowed to call POST /api/webhooks/{Name}.
type Instance struct {
	Name         string
	Type         string // arr.Sonarr or arr.Radarr
	Token        string // Basic auth password; empty rejects every call
	PathMappings []arr.PathMapping
}

type webhooksHandler struct {
	translations translationsHandler
	instances    map[string]Instance
}

func newWebhooksHandler(t translationsHandler, instances []Instance) webhooksHandler {
	h := webhooksHandler{translations: t, instances: map[string]Instance{}}
	for _, in := range instances {
		h.instances[in.Name] = in
	}
	return h
}

// authenticate checks the Basic auth password against the instance's token
// in constant time (R2). Unknown instances and instances without a token
// are compared too, so the answer does not reveal which one failed.
func (h webhooksHandler) authenticate(r *http.Request) (Instance, bool) {
	in, found := h.instances[r.PathValue("name")]
	_, password, _ := r.BasicAuth()
	got, want := sha256.Sum256([]byte(password)), sha256.Sum256([]byte(in.Token))
	match := subtle.ConstantTimeCompare(got[:], want[:]) == 1
	return in, match && found && in.Token != ""
}

// receive handles POST /api/webhooks/{name} from Sonarr and Radarr.
func (h webhooksHandler) receive(w http.ResponseWriter, r *http.Request) {
	in, ok := h.authenticate(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Basic realm="legarr", charset="UTF-8"`)
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !h.translations.available(w) {
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "request body too large")
		return
	}
	ev, err := arr.ParseWebhook(in.Type, data)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	switch ev.Kind {
	case arr.EventTest:
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	case arr.EventIgnored:
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
		return
	case arr.EventImport:
	}

	kind := translation.TriggerSeries
	if in.Type == arr.Radarr {
		kind = translation.TriggerMovie
	}
	trigger := translation.Trigger{Instance: in.Name, Event: ev.Name, Kind: kind, ItemID: ev.ItemID}
	job, created, err := h.translations.svc.SubmitTriggered(r.Context(), arr.MapPath(in.PathMappings, ev.Path), trigger)
	writeSubmitted(w, job, created, err)
}
