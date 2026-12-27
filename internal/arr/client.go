package arr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// RescanTimeout bounds each rescan request (R10).
const RescanTimeout = 30 * time.Second

// Client asks one Sonarr or Radarr instance to rescan.
type Client struct {
	kind   string
	url    string
	apiKey string
	http   *http.Client
}

// New returns a client for the instance of kind at baseURL. timeout bounds
// each request.
func New(kind, baseURL, apiKey string, timeout time.Duration) *Client {
	return &Client{
		kind:   kind,
		url:    strings.TrimRight(baseURL, "/") + "/api/v3/command",
		apiKey: apiKey,
		http:   &http.Client{Timeout: timeout},
	}
}

// Rescan sends RescanSeries (Sonarr) or RescanMovie (Radarr) for id, so the
// *arr picks up the new subtitle (R9). Errors start with request_failed or
// http_status and never contain the API key (R12).
func (c *Client) Rescan(ctx context.Context, id int) error {
	cmd := map[string]any{"name": "RescanSeries", "seriesId": id}
	if c.kind == Radarr {
		cmd = map[string]any{"name": "RescanMovie", "movieId": id}
	}
	body, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return c.scrub(fmt.Errorf("request_failed: %w", err))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", c.apiKey)
	resp, err := c.http.Do(req)
	if err != nil {
		return c.scrub(fmt.Errorf("request_failed: %w", err))
	}
	defer func() { _ = resp.Body.Close() }()
	// The body is never quoted: the *arr may echo the key in it.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("http_status: %s", resp.Status)
	}
	return nil
}

// scrub removes the API key from err's message (R12).
func (c *Client) scrub(err error) error {
	if c.apiKey == "" || !strings.Contains(err.Error(), c.apiKey) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), c.apiKey, "***"))
}

// Rescanners picks the client by instance name; it implements
// translation.Rescanner.
type Rescanners map[string]*Client

// Rescan asks the named instance to rescan the series or movie id.
func (r Rescanners) Rescan(ctx context.Context, instance string, id int) error {
	c, ok := r[instance]
	if !ok {
		return fmt.Errorf("request_failed: unknown instance %q", instance)
	}
	return c.Rescan(ctx, id)
}
