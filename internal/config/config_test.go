package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// CA25: a missing file is created with commented defaults, readable only by
// the owner, and the server starts unconfigured.
func TestCreatesDefault(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "config")
	cfg, created, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Error("created = false")
	}
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("perm = %o, want 600", perm)
	}
	data, _ := os.ReadFile(filepath.Join(dir, FileName))
	if !strings.Contains(string(data), "# ") {
		t.Error("default file has no comments")
	}
	want := Config{
		SourceLanguages: []string{"en", "es", "ja"},
		Translator:      Translator{BatchSize: 50, Timeout: 120 * time.Second},
	}
	if fmt.Sprintf("%+v", cfg) != fmt.Sprintf("%+v", want) {
		t.Errorf("cfg = %+v, want %+v", cfg, want)
	}
	if got := cfg.Missing(); !slices.Equal(got, []string{"translator.base_url", "translator.model", "media_roots"}) {
		t.Errorf("Missing() = %v", got)
	}

	for _, content := range []string{"", "# just a comment\n"} {
		if got, _, err := Load(writeConfig(t, content)); err != nil || fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
			t.Errorf("Load(%q) = %+v, %v; want defaults", content, got, err)
		}
	}

	// Loading again reads the same file without recreating it.
	if _, created, err := Load(dir); err != nil || created {
		t.Errorf("second Load: created = %v, err = %v", created, err)
	}
}

func TestLoadFile(t *testing.T) {
	dir := writeConfig(t, `
media_roots: [/tv, /movies]
source_languages:
  - ja
translator:
  base_url: http://ollama:11434/v1
  api_key: sk-secret
  model: qwen3
  batch_size: 20
  timeout: 2m
`)
	cfg, created, err := Load(dir)
	if err != nil || created {
		t.Fatalf("Load: created = %v, err = %v", created, err)
	}
	tr := cfg.Translator
	if !slices.Equal(cfg.MediaRoots, []string{"/tv", "/movies"}) || !slices.Equal(cfg.SourceLanguages, []string{"ja"}) ||
		tr.BaseURL != "http://ollama:11434/v1" || tr.APIKey.Reveal() != "sk-secret" || tr.Model != "qwen3" ||
		tr.BatchSize != 20 || tr.Timeout != 2*time.Minute {
		t.Errorf("cfg = %+v", cfg)
	}
	if m := cfg.Missing(); len(m) != 0 {
		t.Errorf("Missing() = %v", m)
	}
}

// CA26: environment variables win over the file.
func TestEnvOverrides(t *testing.T) {
	dir := writeConfig(t, "media_roots: [/data]\ntranslator:\n  model: a\n  batch_size: 10\n")
	t.Setenv("LEGARR_TRANSLATOR_MODEL", "b")
	t.Setenv("LEGARR_MEDIA_ROOTS", "/tv, /movies,")
	t.Setenv("LEGARR_SOURCE_LANGUAGES", "es,en")
	t.Setenv("LEGARR_TRANSLATOR_BASE_URL", "https://openrouter.ai/api/v1")
	t.Setenv("LEGARR_TRANSLATOR_API_KEY", "sk-env")
	t.Setenv("LEGARR_TRANSLATOR_BATCH_SIZE", "30")
	t.Setenv("LEGARR_TRANSLATOR_TIMEOUT", "45s")
	cfg, _, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	tr := cfg.Translator
	if tr.Model != "b" || !slices.Equal(cfg.MediaRoots, []string{"/tv", "/movies"}) ||
		!slices.Equal(cfg.SourceLanguages, []string{"es", "en"}) || tr.BaseURL != "https://openrouter.ai/api/v1" ||
		tr.APIKey.Reveal() != "sk-env" || tr.BatchSize != 30 || tr.Timeout != 45*time.Second {
		t.Errorf("cfg = %+v", cfg)
	}
}

// CA27: invalid files stop the server with the file and line in the error.
func TestInvalidFile(t *testing.T) {
	tests := []struct {
		name, content, line string
	}{
		{"invalid yaml", "media_roots: [/tv\ntranslator:\n  model: x\n", "[2:"},
		{"wrong type", "translator:\n  model: x\n  batch_size: \"abc\"\n", "[3:"},
		{"unknown key", "translator:\n  model_name: x\n", "[2:"},
		{"bad duration", "translator:\n  timeout: soon\n", "[2:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeConfig(t, tt.content)
			_, _, err := Load(dir)
			if err == nil {
				t.Fatal("want error")
			}
			msg := err.Error()
			if !strings.Contains(msg, filepath.Join(dir, FileName)) || !strings.Contains(msg, tt.line) {
				t.Errorf("error %q should cite the file and line %s", msg, tt.line)
			}
		})
	}
}

// R16: errors must not quote the file, since it holds the API key.
func TestInvalidFileDoesNotLeakKey(t *testing.T) {
	for _, content := range []string{
		"translator:\n  api_key: sk-segredo\n  batch_size: \"abc\"\n",
		"translator:\n  api_key: sk-segredo\n  model: [x\n",
		"translator:\n  api_key: sk-segredo\n  timeout: soon\n",
	} {
		_, _, err := Load(writeConfig(t, content))
		if err == nil || strings.Contains(err.Error(), "sk-segredo") {
			t.Errorf("err = %v, want an error without the key", err)
		}
	}
}

func TestInvalidValues(t *testing.T) {
	tests := []struct {
		name, content string
		env           map[string]string
		want          string
	}{
		{"relative media root", "media_roots: [tv]\n", nil, "media_roots"},
		{"zero batch size", "translator:\n  batch_size: 0\n", nil, "batch_size"},
		{"no languages", "source_languages: []\n", nil, "source_languages"},
		{"bad base url", "translator:\n  base_url: ollama:11434\n", nil, "base_url"},
		{"bad env batch size", "", map[string]string{"LEGARR_TRANSLATOR_BATCH_SIZE": "abc"}, "LEGARR_TRANSLATOR_BATCH_SIZE"},
		{"bad env timeout", "", map[string]string{"LEGARR_TRANSLATOR_TIMEOUT": "soon"}, "LEGARR_TRANSLATOR_TIMEOUT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeConfig(t, tt.content)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if _, _, err := Load(dir); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to mention %s", err, tt.want)
			}
		})
	}
}

// R16: the API key never shows up when the config is printed or logged.
func TestSecretRedacted(t *testing.T) {
	cfg := Config{Translator: Translator{APIKey: Secret("sk-segredo"), Model: "m"}}
	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("config", "cfg", cfg, "key", cfg.Translator.APIKey)
	js, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	outputs := map[string]string{
		"%v":   fmt.Sprintf("%v", cfg),
		"%+v":  fmt.Sprintf("%+v", cfg),
		"%#v":  fmt.Sprintf("%#v", cfg),
		"%s":   fmt.Sprintf("key=%s", cfg.Translator.APIKey),
		"slog": logs.String(),
		"json": string(js),
	}
	for name, out := range outputs {
		if strings.Contains(out, "sk-segredo") {
			t.Errorf("%s leaks the key: %s", name, out)
		}
	}
	if cfg.Translator.APIKey.Reveal() != "sk-segredo" {
		t.Error("Reveal() lost the key")
	}
	if Secret("").String() != "" {
		t.Error("empty secret should print empty")
	}
}

const instancesYAML = `
instances:
  - name: sonarr-tv
    type: sonarr
    url: http://sonarr:8989
    api_key: sonarr-key
    webhook_token: tv-token-0123456789abcdef0123456789
    path_mappings:
      - from: /data/tv
        to: /tv
  - name: radarr
    type: radarr
    url: https://radarr.example.com/
    api_key: radarr-key
    path_mappings:
      - {from: /data/movies, to: /movies}
`

// CA1: Sonarr and Radarr instances load with every field.
func TestInstances(t *testing.T) {
	cfg, _, err := Load(writeConfig(t, instancesYAML))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Instances) != 2 {
		t.Fatalf("Instances = %+v", cfg.Instances)
	}
	tv, movies := cfg.Instances[0], cfg.Instances[1]
	if tv.Name != "sonarr-tv" || tv.Type != InstanceSonarr || tv.URL != "http://sonarr:8989" ||
		tv.APIKey.Reveal() != "sonarr-key" || tv.WebhookToken.Reveal() != "tv-token-0123456789abcdef0123456789" ||
		!slices.Equal(tv.PathMappings, []PathMapping{{From: "/data/tv", To: "/tv"}}) {
		t.Errorf("sonarr instance = %+v", tv)
	}
	if movies.Name != "radarr" || movies.Type != InstanceRadarr || movies.URL != "https://radarr.example.com/" ||
		movies.APIKey.Reveal() != "radarr-key" || movies.WebhookToken != "" ||
		!slices.Equal(movies.PathMappings, []PathMapping{{From: "/data/movies", To: "/movies"}}) {
		t.Errorf("radarr instance = %+v", movies)
	}

	cfg, _, err = Load(writeConfig(t, "media_roots: [/tv]\n"))
	if err != nil || len(cfg.Instances) != 0 {
		t.Errorf("no instances: %+v, %v", cfg.Instances, err)
	}
}

// CA2: invalid instances stop the server with the file and line.
func TestInstancesInvalid(t *testing.T) {
	item := func(fields string) string {
		return "instances:\n  - name: tv\n    type: sonarr\n    url: http://sonarr:8989\n    api_key: k\n" + fields
	}
	tests := []struct {
		name, content, want, line string
	}{
		{"duplicate name", item("") + "  - name: tv\n    type: radarr\n    url: http://radarr:7878\n    api_key: k\n", "already used", "[6:"},
		{"bad name", "instances:\n  - name: My_TV\n    type: sonarr\n    url: http://s\n    api_key: k\n", "name", "[2:"},
		{"unknown type", "instances:\n  - name: music\n    type: lidarr\n    url: http://l\n    api_key: k\n", "lidarr", "[3:"},
		{"url without scheme", "instances:\n  - name: tv\n    type: sonarr\n    url: sonarr:8989\n    api_key: k\n", "url", "[4:"},
		{"missing api key", "instances:\n  - name: tv\n    type: sonarr\n    url: http://s\n", "api_key", "[2:"},
		{"relative from", item("    path_mappings:\n      - from: data/tv\n        to: /tv\n"), "from", "[7:"},
		{"relative to", item("    path_mappings:\n      - from: /data/tv\n        to: tv\n"), "to", "[8:"},
		{"unknown key", item("    token: x\n"), "token", "[6:"},
		{"short webhook token", item("    webhook_token: sonarr\n"), "at least 32", "[6:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeConfig(t, tt.content)
			_, _, err := Load(dir)
			if err == nil {
				t.Fatal("want error")
			}
			msg := err.Error()
			if !strings.Contains(msg, filepath.Join(dir, FileName)) || !strings.Contains(msg, tt.line) || !strings.Contains(msg, tt.want) {
				t.Errorf("error %q should cite the file, line %s and %q", msg, tt.line, tt.want)
			}
			if strings.Contains(msg, "k\n") {
				t.Errorf("error quotes the file: %q", msg)
			}
		})
	}
}

// CA3: instance secrets never show up when the config is printed or logged.
func TestInstanceSecretsRedacted(t *testing.T) {
	cfg, _, err := Load(writeConfig(t, instancesYAML))
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("config", "cfg", cfg, "instances", cfg.Instances)
	js, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{
		"%v":   fmt.Sprintf("%v", cfg),
		"%+v":  fmt.Sprintf("%+v", cfg),
		"%#v":  fmt.Sprintf("%#v", cfg),
		"slog": logs.String(),
		"json": string(js),
	} {
		for _, secret := range []string{"sonarr-key", "radarr-key", "tv-token-0123456789abcdef0123456789"} {
			if strings.Contains(out, secret) {
				t.Errorf("%s leaks %s: %s", name, secret, out)
			}
		}
	}
}
