package openai

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/translation"
)

type chatRequest struct {
	Model    string `json:"model"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

// provider fakes /v1/chat/completions, recording the last request and
// answering with content (or status and body when status != 200).
type provider struct {
	*httptest.Server
	req     chatRequest
	auth    string
	path    string
	content string
	status  int
	body    string
}

func newProvider(t *testing.T) *provider {
	p := &provider{status: http.StatusOK}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.path = r.Method + " " + r.URL.Path
		p.auth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &p.req); err != nil {
			t.Errorf("request body: %v", err)
		}
		if p.status != http.StatusOK {
			w.WriteHeader(p.status)
			_, _ = io.WriteString(w, p.body)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": p.content}}},
		})
	}))
	t.Cleanup(p.Close)
	return p
}

var batch = translation.Batch{
	SourceLanguage: "en",
	TargetLanguage: "pt-BR",
	Context:        []string{"Oi."},
	Lines:          []translation.Line{{ID: 7, Text: "Hello<1> there"}, {ID: 8, Text: "Bye\nnow"}},
}

// CA29: model, messages and auth go out; texts by ID come back.
func TestTranslate(t *testing.T) {
	p := newProvider(t)
	p.content = "```json\n{\"7\": \"Olá<1> aí\", \"8\": \"Tchau\\nagora\"}\n```"
	c := New(p.URL+"/v1/", "sk-test", "qwen3", time.Minute)

	got, err := c.Translate(t.Context(), batch)
	if err != nil {
		t.Fatal(err)
	}
	want := []translation.Line{{ID: 7, Text: "Olá<1> aí"}, {ID: 8, Text: "Tchau\nagora"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if p.path != "POST /v1/chat/completions" || p.auth != "Bearer sk-test" || p.req.Model != "qwen3" {
		t.Errorf("request = %s, auth %q, model %q", p.path, p.auth, p.req.Model)
	}
	if len(p.req.Messages) != 2 || p.req.Messages[0].Role != "system" || p.req.Messages[1].Role != "user" {
		t.Fatalf("messages = %+v", p.req.Messages)
	}
	if sys := p.req.Messages[0].Content; !strings.Contains(sys, "<1>") || !strings.Contains(sys, "pt-BR") {
		t.Errorf("system prompt should explain markers and target: %s", sys)
	}
	var user struct {
		SourceLanguage string            `json:"source_language"`
		TargetLanguage string            `json:"target_language"`
		Context        []string          `json:"context"`
		Lines          map[string]string `json:"lines"`
	}
	if err := json.Unmarshal([]byte(p.req.Messages[1].Content), &user); err != nil {
		t.Fatalf("user message is not JSON: %v", err)
	}
	if user.SourceLanguage != "en" || user.TargetLanguage != "pt-BR" || len(user.Context) != 1 ||
		user.Lines["7"] != "Hello<1> there" || user.Lines["8"] != "Bye\nnow" {
		t.Errorf("user message = %+v", user)
	}
}

func TestNoKeyNoAuthorization(t *testing.T) {
	p := newProvider(t)
	p.content = `{"7": "a", "8": "b"}`
	if _, err := New(p.URL+"/v1", "", "m", time.Minute).Translate(t.Context(), batch); err != nil {
		t.Fatal(err)
	}
	if p.auth != "" {
		t.Errorf("Authorization = %q, want none", p.auth)
	}
}

// Duplicates and extras are returned as is: the core validates IDs (R7).
func TestKeepsDuplicateIDs(t *testing.T) {
	p := newProvider(t)
	p.content = `Sure! {"7": "a", "7": "b", "9": "c"}`
	got, err := New(p.URL, "", "m", time.Minute).Translate(t.Context(), batch)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].ID != 7 || got[1].ID != 7 || got[2].ID != 9 {
		t.Errorf("got %+v", got)
	}
}

func TestBadContent(t *testing.T) {
	for _, content := range []string{"no json here", `{"seven": "a"}`, `{"7": 1}`, `["a"]`, `{"7": "a"`} {
		p := newProvider(t)
		p.content = content
		if got, err := New(p.URL, "", "m", time.Minute).Translate(t.Context(), batch); err == nil {
			t.Errorf("content %q: got %+v, want error", content, got)
		}
	}
}

// CA28 (adapter side): providers echo the key in 401 bodies; it must not
// reach the error.
func TestHTTPErrorScrubsKey(t *testing.T) {
	p := newProvider(t)
	p.status = http.StatusUnauthorized
	p.body = `{"error": {"message": "Incorrect API key provided: sk-segredo"}}`
	_, err := New(p.URL, "sk-segredo", "m", time.Minute).Translate(t.Context(), batch)
	if err == nil {
		t.Fatal("want error")
	}
	if msg := err.Error(); strings.Contains(msg, "sk-segredo") || !strings.Contains(msg, "401") {
		t.Errorf("err = %q", msg)
	}
}

func TestTimeout(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	defer srv.Close()
	defer close(stop) // runs first, so Close does not wait for the handler
	start := time.Now()
	if _, err := New(srv.URL, "", "m", 50*time.Millisecond).Translate(t.Context(), batch); err == nil {
		t.Fatal("want timeout error")
	}
	if time.Since(start) > 5*time.Second {
		t.Error("timeout not applied")
	}
}
