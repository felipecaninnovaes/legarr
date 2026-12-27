package arr

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseWebhook(t *testing.T) {
	tests := []struct {
		name, kind string
		body       string
		fixture    string
		want       Event
	}{
		// CA6
		{name: "test", kind: Sonarr, fixture: "sonarr-test.json", want: Event{Kind: EventTest, Name: "Test"}},
		// CA7
		{name: "sonarr download", kind: Sonarr, fixture: "sonarr-download.json",
			want: Event{Kind: EventImport, Name: "Download", Path: "/data/tv/Show/Season 01/Show - S01E01.mkv", ItemID: 42}},
		// CA8
		{name: "radarr upgrade", kind: Radarr, fixture: "radarr-download.json",
			want: Event{Kind: EventImport, Name: "Download", Path: "/data/movies/Movie (2020)/Movie (2020).mkv", ItemID: 7}},
		// CA9
		{name: "grab", kind: Sonarr, fixture: "sonarr-grab.json", want: Event{Kind: EventIgnored, Name: "Grab"}},
		{name: "rename", kind: Sonarr, body: `{"eventType":"Rename","series":{"id":1}}`, want: Event{Kind: EventIgnored, Name: "Rename"}},
		{name: "file delete", kind: Sonarr, body: `{"eventType":"EpisodeFileDelete"}`, want: Event{Kind: EventIgnored, Name: "EpisodeFileDelete"}},
		{name: "health", kind: Radarr, body: `{"eventType":"Health","level":"warning"}`, want: Event{Kind: EventIgnored, Name: "Health"}},
		{name: "lowercase event", kind: Sonarr, body: `{"eventType":"download","episodeFile":{"path":"/tv/a.mkv"}}`, want: Event{Kind: EventIgnored, Name: "download"}},
		// R5: Sonarr v4 On Import Complete uses eventType Download with a list.
		{name: "import complete", kind: Sonarr, fixture: "sonarr-import-complete.json", want: Event{Kind: EventIgnored, Name: "Download"}},
		// A missing id still creates the job; the rescan fails later.
		{name: "missing series id", kind: Sonarr, body: `{"eventType":"Download","episodeFile":{"path":"/tv/a.mkv"}}`,
			want: Event{Kind: EventImport, Name: "Download", Path: "/tv/a.mkv"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := []byte(tt.body)
			if tt.fixture != "" {
				body = fixture(t, tt.fixture)
			}
			got, err := ParseWebhook(tt.kind, body)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

// CA10 and malformed input: errors wrap ErrInvalidPayload.
func TestParseWebhookInvalid(t *testing.T) {
	tests := []struct {
		name, kind, want string
		body             []byte
	}{
		{"radarr payload to sonarr", Sonarr, "episodeFile", fixture(t, "radarr-download.json")},
		{"sonarr payload to radarr", Radarr, "movieFile", fixture(t, "sonarr-download.json")},
		{"no file path", Sonarr, "episodeFile", []byte(`{"eventType":"Download","series":{"id":1},"episodeFile":{"id":3}}`)},
		{"no event type", Sonarr, "eventType", []byte(`{"series":{"id":1}}`)},
		{"empty object", Radarr, "eventType", []byte(`{}`)},
		{"empty body", Sonarr, "JSON", nil},
		{"malformed", Sonarr, "JSON", []byte(`{"eventType":`)},
		{"trailing data", Sonarr, "JSON", []byte(`{"eventType":"Test"} {}`)},
		{"not an object", Sonarr, "JSON", []byte(`["Test"]`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseWebhook(tt.kind, tt.body)
			if !errors.Is(err, ErrInvalidPayload) || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want ErrInvalidPayload mentioning %q", err, tt.want)
			}
		})
	}
}
