package draft

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
)

// DefaultModel is used when no model is given.
const DefaultModel = "claude-sonnet-5-5"

// API drafts by calling the Anthropic Messages API directly. It cannot explore
// the repo, so it sends a summary of the tree and the key files with the prompt.
type API struct {
	Key     string
	Model   string
	BaseURL string // defaults to https://api.anthropic.com
	Client  *http.Client
}

func (a API) Name() string { return "Anthropic API (" + a.model() + ")" }

func (a API) model() string {
	if a.Model == "" {
		return DefaultModel
	}
	return a.Model
}

func (a API) Draft(ctx context.Context, req Request) (string, error) {
	files, err := repo.Files(req.Dir, "HEAD")
	if err != nil {
		return "", err
	}
	repoContext := RepoContext(req.Dir, files)
	req.Log.Block("repo context sent to the API", repoContext)
	return a.send(ctx, req.Prompt+"\n\n"+repoContext, 8192, req.Log)
}

// Complete sends a prompt as it is, with nothing added, and returns the reply.
func (a API) Complete(ctx context.Context, prompt string, lg *Log) (string, error) {
	return a.send(ctx, prompt, 4096, lg)
}

func (a API) ModelName() string { return a.model() }

func (a API) send(ctx context.Context, content string, maxTokens int, lg *Log) (string, error) {
	req := Request{Log: lg}
	body, _ := json.Marshal(map[string]any{
		"model":      a.model(),
		"max_tokens": maxTokens,
		"messages": []map[string]string{
			{"role": "user", "content": content},
		},
	})
	base := a.BaseURL
	if base == "" {
		base = "https://api.anthropic.com"
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	hr.Header.Set("x-api-key", a.Key)
	hr.Header.Set("anthropic-version", "2023-06-01")
	hr.Header.Set("content-type", "application/json")
	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	req.Log.Printf("POST %s model=%s request=%d bytes", hr.URL, a.model(), len(body))
	began := time.Now()
	resp, err := client.Do(hr)
	if err != nil {
		return "", fmt.Errorf("API request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	req.Log.Printf("HTTP %s in %s (%d bytes)", resp.Status, time.Since(began).Round(time.Millisecond), len(raw))
	if resp.StatusCode != http.StatusOK {
		req.Log.Block("API error body", string(raw))
	}

	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &parsed)
	if resp.StatusCode != http.StatusOK {
		msg := parsed.Error.Message
		if msg == "" {
			msg = tail(string(raw), 300)
		}
		return "", fmt.Errorf("API returned %s: %s", resp.Status, msg)
	}
	var out strings.Builder
	for _, c := range parsed.Content {
		if c.Type == "text" {
			out.WriteString(c.Text)
		}
	}
	if out.Len() == 0 {
		return "", fmt.Errorf("API reply had no text")
	}
	return out.String(), nil
}
