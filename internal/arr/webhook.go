// Package arr integrates legarr with Sonarr and Radarr: it reads their
// webhooks, maps their paths to legarr's and asks them to rescan.
package arr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// Instance types, as in config.yaml.
const (
	Sonarr = "sonarr"
	Radarr = "radarr"
)

// EventKind is what legarr does with a webhook.
type EventKind int

// Event kinds.
const (
	EventIgnored EventKind = iota // any other event: answered, no job
	EventTest                     // the "Test" button in the *arr
	EventImport                   // a file was imported or upgraded
)

// Event is the part of a webhook legarr uses.
type Event struct {
	Kind   EventKind
	Name   string // eventType, as sent
	Path   string // imported file, as the *arr sees it (EventImport)
	ItemID int    // series or movie id; 0 when missing
}

// ErrInvalidPayload wraps every ParseWebhook error.
var ErrInvalidPayload = errors.New("invalid webhook payload")

// The *arr serialize eventType as the PascalCase enum name (Sonarr v4,
// Radarr v5: Notifications/Webhook/WebhookEventType.cs).
const (
	eventTest     = "Test"
	eventDownload = "Download"
)

type file struct {
	Path string `json:"path"`
}

type item struct {
	ID int `json:"id"`
}

type payload struct {
	EventType    *string           `json:"eventType"`
	Series       *item             `json:"series"`
	EpisodeFile  *file             `json:"episodeFile"`
	EpisodeFiles []json.RawMessage `json:"episodeFiles"`
	Movie        *item             `json:"movie"`
	MovieFile    *file             `json:"movieFile"`
}

// ParseWebhook reads a webhook sent by an instance of kind (Sonarr or
// Radarr). Download events take the path from episodeFile or movieFile
// (R5); every other eventType is ignored (R4).
func ParseWebhook(kind string, body []byte) (Event, error) {
	var p payload
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&p); err != nil || dec.More() {
		return Event{}, fmt.Errorf("%w: body must be a JSON object", ErrInvalidPayload)
	}
	if p.EventType == nil || *p.EventType == "" {
		return Event{}, fmt.Errorf("%w: eventType is missing", ErrInvalidPayload)
	}
	ev := Event{Name: *p.EventType}
	switch ev.Name {
	case eventTest:
		ev.Kind = EventTest
		return ev, nil
	case eventDownload:
	default:
		return ev, nil
	}

	f, field, it := p.EpisodeFile, "episodeFile", p.Series
	if kind == Radarr {
		f, field, it = p.MovieFile, "movieFile", p.Movie
	}
	if f == nil || f.Path == "" {
		// Sonarr v4 "On Import Complete" also says Download, but lists every
		// file of the release; each one already came in its own webhook.
		if kind == Sonarr && f == nil && p.EpisodeFiles != nil {
			return ev, nil
		}
		return Event{}, fmt.Errorf("%w: %s.path is missing (is this a %s instance?)", ErrInvalidPayload, field, kind)
	}
	ev.Kind, ev.Path = EventImport, f.Path
	if it != nil {
		ev.ItemID = it.ID
	}
	return ev, nil
}
