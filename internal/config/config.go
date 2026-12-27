// Package config loads legarr settings from $LEGARR_CONFIG_DIR/config.yaml
// and environment variables (env > file > defaults). See ADR 0004.
package config

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
)

// FileName is the configuration file inside the config directory.
const FileName = "config.yaml"

// DefaultDir is used when LEGARR_CONFIG_DIR is unset (the *arr convention).
const DefaultDir = "/config"

//go:embed default.yaml
var defaultFile []byte

// Config holds legarr settings.
type Config struct {
	MediaRoots      []string   `yaml:"media_roots"`
	SourceLanguages []string   `yaml:"source_languages"`
	Translator      Translator `yaml:"translator"`
	Instances       []Instance `yaml:"instances"`
}

// Instance types.
const (
	InstanceSonarr = "sonarr"
	InstanceRadarr = "radarr"
)

// Instance is a Sonarr or Radarr server that sends webhooks to legarr and
// gets rescan requests back. Instances exist only in the file (ADR 0005).
type Instance struct {
	Name         string        `yaml:"name"`
	Type         string        `yaml:"type"`
	URL          string        `yaml:"url"`
	APIKey       Secret        `yaml:"api_key"`
	WebhookToken Secret        `yaml:"webhook_token"`
	PathMappings []PathMapping `yaml:"path_mappings"`
}

// PathMapping rewrites a path prefix as the instance sees it (From) into the
// same path as legarr sees it (To).
type PathMapping struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
}

// Translator configures the OpenAI-compatible translation provider.
type Translator struct {
	BaseURL   string        `yaml:"base_url"`
	APIKey    Secret        `yaml:"api_key"`
	Model     string        `yaml:"model"`
	BatchSize int           `yaml:"batch_size"`
	Timeout   time.Duration `yaml:"timeout"`
}

// Secret is a string that never prints itself (R16). Use Reveal to read it.
type Secret string

const redacted = "***"

// Reveal returns the secret value.
func (s Secret) Reveal() string { return string(s) }

func (s Secret) String() string {
	if s == "" {
		return ""
	}
	return redacted
}

// GoString keeps %#v from printing the value.
func (s Secret) GoString() string { return strconv.Quote(s.String()) }

// LogValue keeps slog from printing the value.
func (s Secret) LogValue() slog.Value { return slog.StringValue(s.String()) }

// MarshalJSON keeps encoding/json from printing the value.
func (s Secret) MarshalJSON() ([]byte, error) { return []byte(strconv.Quote(s.String())), nil }

// Dir returns the configuration directory from LEGARR_CONFIG_DIR.
func Dir() string {
	if d := os.Getenv("LEGARR_CONFIG_DIR"); d != "" {
		return d
	}
	return DefaultDir
}

func defaults() Config {
	return Config{
		SourceLanguages: []string{"en", "es", "ja"},
		Translator:      Translator{BatchSize: 50, Timeout: 120 * time.Second},
	}
}

// Load reads dir/config.yaml, creating it with commented defaults (mode
// 0600) if missing, and applies environment overrides. created reports
// whether the file was just written. Invalid files, unknown keys and wrong
// types are errors that cite the file and line.
func Load(dir string) (cfg Config, created bool, err error) {
	path := filepath.Join(dir, FileName)
	data, err := os.ReadFile(path) //nolint:gosec // path comes from the operator's LEGARR_CONFIG_DIR
	if errors.Is(err, fs.ErrNotExist) {
		data, err = defaultFile, create(dir, path)
		created = err == nil
	}
	if err != nil {
		return Config{}, false, fmt.Errorf("config %s: %w", path, err)
	}

	cfg, err = decode(data)
	if err != nil {
		return Config{}, false, fmt.Errorf("config %s: %w", path, err)
	}
	if err := cfg.applyEnv(); err != nil {
		return Config{}, false, err
	}
	if err := cfg.validate(); err != nil {
		return Config{}, false, fmt.Errorf("config %s: %w", path, err)
	}
	return cfg, created, nil
}

// fileConfig mirrors the YAML layout; durations are read as text so a bad
// value can be reported with its line.
type fileConfig struct {
	MediaRoots      []string `yaml:"media_roots"`
	SourceLanguages []string `yaml:"source_languages"`
	Translator      struct {
		BaseURL   string `yaml:"base_url"`
		APIKey    Secret `yaml:"api_key"`
		Model     string `yaml:"model"`
		BatchSize int    `yaml:"batch_size"`
		Timeout   string `yaml:"timeout"`
	} `yaml:"translator"`
	Instances []Instance `yaml:"instances"`
}

func decode(data []byte) (Config, error) {
	d := defaults()
	var f fileConfig
	f.MediaRoots, f.SourceLanguages = d.MediaRoots, d.SourceLanguages
	f.Translator.BatchSize, f.Translator.Timeout = d.Translator.BatchSize, d.Translator.Timeout.String()
	// An empty or comment-only document would zero every default.
	var top map[string]any
	if err := yaml.Unmarshal(data, &top); err == nil && len(top) == 0 {
		return d, nil
	}
	if err := yaml.UnmarshalWithOptions(data, &f, yaml.Strict()); err != nil {
		// No source excerpt: the file may hold the API key (R16).
		return Config{}, errors.New(yaml.FormatError(err, false, false))
	}
	timeout, err := time.ParseDuration(f.Translator.Timeout)
	if err != nil {
		return Config{}, fmt.Errorf("%stranslator.timeout: %q is not a duration such as 120s", position(data, "$.translator.timeout"), f.Translator.Timeout)
	}
	if err := validateInstances(data, f.Instances); err != nil {
		return Config{}, err
	}
	return Config{
		MediaRoots:      f.MediaRoots,
		SourceLanguages: f.SourceLanguages,
		Translator: Translator{
			BaseURL:   f.Translator.BaseURL,
			APIKey:    f.Translator.APIKey,
			Model:     f.Translator.Model,
			BatchSize: f.Translator.BatchSize,
			Timeout:   timeout,
		},
		Instances: f.Instances,
	}, nil
}

var instanceName = regexp.MustCompile(`^[a-z0-9-]+$`)

// minWebhookToken keeps tokens out of brute-force reach: the webhook route
// has no rate limit.
const minWebhookToken = 32

// validateInstances checks instances here rather than in validate, because
// only the raw file can tell the line of each item (CA2).
func validateInstances(data []byte, instances []Instance) error {
	seen := map[string]bool{}
	for i, in := range instances {
		field := fmt.Sprintf("instances[%d]", i)
		fail := func(key, format string, args ...any) error {
			pos := position(data, "$."+field+"."+key)
			if pos == "" {
				pos = position(data, "$."+field)
			}
			return fmt.Errorf("%s%s.%s: %s", pos, field, key, fmt.Sprintf(format, args...))
		}
		switch {
		case !instanceName.MatchString(in.Name):
			return fail("name", "%q must use only lowercase letters, digits and hyphens", in.Name)
		case seen[in.Name]:
			return fail("name", "%q is already used by another instance", in.Name)
		case in.Type != InstanceSonarr && in.Type != InstanceRadarr:
			return fail("type", "%q must be sonarr or radarr", in.Type)
		case !isHTTPURL(in.URL):
			return fail("url", "%q must be an http(s) URL", in.URL)
		case in.APIKey == "":
			return fail("api_key", "required")
		case in.WebhookToken != "" && len(in.WebhookToken) < minWebhookToken:
			return fail("webhook_token", "must have at least %d characters (try openssl rand -hex 32)", minWebhookToken)
		}
		seen[in.Name] = true
		for j, m := range in.PathMappings {
			if !filepath.IsAbs(m.From) {
				return fail(fmt.Sprintf("path_mappings[%d].from", j), "%q must be an absolute path", m.From)
			}
			if !filepath.IsAbs(m.To) {
				return fail(fmt.Sprintf("path_mappings[%d].to", j), "%q must be an absolute path", m.To)
			}
		}
	}
	return nil
}

func isHTTPURL(u string) bool {
	parsed, err := url.Parse(u)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// position returns "[line:column] " for the node at a YAML path, or "".
func position(data []byte, path string) string {
	p, err := yaml.PathString(path)
	if err != nil {
		return ""
	}
	node, err := p.ReadNode(bytes.NewReader(data))
	if err != nil || node == nil || node.GetToken() == nil {
		return ""
	}
	pos := node.GetToken().Position
	return fmt.Sprintf("[%d:%d] ", pos.Line, pos.Column)
}

func create(dir, path string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // see Load
	if err != nil {
		return err
	}
	_, err = f.Write(defaultFile)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (c *Config) applyEnv() error {
	list := func(v string) []string {
		var out []string
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	if v, ok := os.LookupEnv("LEGARR_MEDIA_ROOTS"); ok {
		c.MediaRoots = list(v)
	}
	if v, ok := os.LookupEnv("LEGARR_SOURCE_LANGUAGES"); ok {
		c.SourceLanguages = list(v)
	}
	if v, ok := os.LookupEnv("LEGARR_TRANSLATOR_BASE_URL"); ok {
		c.Translator.BaseURL = v
	}
	if v, ok := os.LookupEnv("LEGARR_TRANSLATOR_API_KEY"); ok {
		c.Translator.APIKey = Secret(v)
	}
	if v, ok := os.LookupEnv("LEGARR_TRANSLATOR_MODEL"); ok {
		c.Translator.Model = v
	}
	if v, ok := os.LookupEnv("LEGARR_TRANSLATOR_BATCH_SIZE"); ok {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("LEGARR_TRANSLATOR_BATCH_SIZE: %q is not a number", v)
		}
		c.Translator.BatchSize = n
	}
	if v, ok := os.LookupEnv("LEGARR_TRANSLATOR_TIMEOUT"); ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("LEGARR_TRANSLATOR_TIMEOUT: %q is not a duration such as 120s", v)
		}
		c.Translator.Timeout = d
	}
	return nil
}

func (c *Config) validate() error {
	for _, r := range c.MediaRoots {
		if !filepath.IsAbs(r) {
			return fmt.Errorf("media_roots: %q must be an absolute path", r)
		}
	}
	if len(c.SourceLanguages) == 0 {
		return errors.New("source_languages: list at least one language")
	}
	if c.Translator.BatchSize < 1 {
		return fmt.Errorf("translator.batch_size: must be at least 1, got %d", c.Translator.BatchSize)
	}
	if c.Translator.Timeout <= 0 {
		return errors.New("translator.timeout: must be positive")
	}
	if u := c.Translator.BaseURL; u != "" && !isHTTPURL(u) {
		return fmt.Errorf("translator.base_url: %q must be an http(s) URL", u)
	}
	return nil
}

// Missing lists the settings required before translations can run (R15).
func (c Config) Missing() []string {
	var m []string
	if c.Translator.BaseURL == "" {
		m = append(m, "translator.base_url")
	}
	if c.Translator.Model == "" {
		m = append(m, "translator.model")
	}
	if len(c.MediaRoots) == 0 {
		m = append(m, "media_roots")
	}
	return m
}
