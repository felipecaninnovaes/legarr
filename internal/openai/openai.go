// Package openai implements translation.Translator over the OpenAI-compatible
// chat completions API (Ollama, OpenRouter, LM Studio, ...).
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/translation"
)

// maxBody bounds how much of a provider response is read.
const maxBody = 10 << 20

// Client calls POST {baseURL}/chat/completions.
type Client struct {
	baseURL string
	apiKey  string
	model   string
	http    *http.Client
}

// New returns a client; apiKey may be empty (e.g. local Ollama). timeout
// bounds each request.
func New(baseURL, apiKey, model string, timeout time.Duration) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		model:   model,
		http:    &http.Client{Timeout: timeout},
	}
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Translate sends one batch and parses the JSON object of translations. IDs
// are returned as received, duplicates included: validation is the caller's.
func (c *Client) Translate(ctx context.Context, b translation.Batch) ([]translation.Line, error) {
	user, err := userMessage(b)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{
		"model":    c.model,
		"stream":   false,
		"messages": []message{{Role: "system", Content: systemPrompt}, {Role: "user", Content: user}},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, c.scrub(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.http.Do(req) //nolint:gosec // the URL is the operator-configured provider
	if err != nil {
		return nil, c.scrub(fmt.Errorf("provider request: %w", err))
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, c.scrub(fmt.Errorf("provider response: %w", err))
	}
	if resp.StatusCode != http.StatusOK {
		snippet := strings.TrimSpace(string(data[:min(len(data), 500)]))
		return nil, c.scrub(fmt.Errorf("provider returned HTTP %d: %s", resp.StatusCode, snippet))
	}

	var out struct {
		Choices []struct {
			Message message `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("provider response is not a chat completion: %w", err)
	}
	if len(out.Choices) == 0 {
		return nil, errors.New("provider response has no choices")
	}
	lines, err := parseLines(out.Choices[0].Message.Content)
	return lines, c.scrub(err)
}

// userMessage encodes the batch as JSON, keeping lines in ID order.
func userMessage(b translation.Batch) (string, error) {
	var lines bytes.Buffer
	lines.WriteByte('{')
	for i, l := range b.Lines {
		text, err := json.Marshal(l.Text)
		if err != nil {
			return "", err
		}
		if i > 0 {
			lines.WriteByte(',')
		}
		fmt.Fprintf(&lines, `"%d":%s`, l.ID, text)
	}
	lines.WriteByte('}')
	ctx := b.Context
	if ctx == nil {
		ctx = []string{}
	}
	msg, err := json.Marshal(struct {
		SourceLanguage string          `json:"source_language"`
		TargetLanguage string          `json:"target_language"`
		Context        []string        `json:"context"`
		Lines          json.RawMessage `json:"lines"`
	}{b.SourceLanguage, b.TargetLanguage, ctx, lines.Bytes()})
	return string(msg), err
}

// parseLines reads the first JSON object in content (models often wrap it
// in a code fence or prose) as {"<id>": "<text>"}.
func parseLines(content string) ([]translation.Line, error) {
	start, end := strings.IndexByte(content, '{'), strings.LastIndexByte(content, '}')
	if start < 0 || end < start {
		return nil, errors.New("translation is not a JSON object")
	}
	dec := json.NewDecoder(strings.NewReader(content[start : end+1]))
	if _, err := dec.Token(); err != nil { // '{'
		return nil, fmt.Errorf("translation is not a JSON object: %w", err)
	}
	var lines []translation.Line
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("translation is not valid JSON: %w", err)
		}
		id, err := strconv.Atoi(tok.(string))
		if err != nil {
			return nil, fmt.Errorf("translation has non-numeric id %q", tok)
		}
		var text string
		if err := dec.Decode(&text); err != nil {
			return nil, fmt.Errorf("translation for id %d is not a string", id)
		}
		lines = append(lines, translation.Line{ID: id, Text: text})
	}
	if _, err := dec.Token(); err != nil { // '}'
		return nil, fmt.Errorf("translation is not valid JSON: %w", err)
	}
	return lines, nil
}

// scrub removes the API key from err's message (R16): providers echo it in
// authentication errors.
func (c *Client) scrub(err error) error {
	if err == nil || c.apiKey == "" || !strings.Contains(err.Error(), c.apiKey) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), c.apiKey, "***"))
}
