package draft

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

	"github.com/Diffora-dev/diffora/pkg/repo"
)

// DefaultOpenAIBaseURL is used when no base URL is given.
const DefaultOpenAIBaseURL = "https://api.openai.com/v1"

// OpenAI drafts by calling an OpenAI-compatible chat completions API: OpenAI
// itself or a local model server that speaks the same protocol. Like API, it
// cannot explore the repo, so it sends a summary of the tree and the key files.
type OpenAI struct {
	Key     string // optional for a local server that needs none
	Model   string // required
	BaseURL string // defaults to DefaultOpenAIBaseURL; the path /chat/completions is added
	Client  *http.Client
}

func (o OpenAI) Name() string { return "OpenAI-compatible API (" + o.Model + ")" }

func (o OpenAI) ModelName() string { return o.Model }

func (o OpenAI) Draft(ctx context.Context, req Request) (string, error) {
	files, err := repo.Files(req.Dir, "HEAD")
	if err != nil {
		return "", err
	}
	repoContext := RepoContext(req.Dir, files)
	req.Log.Block("repo context sent to the API", repoContext)
	return o.send(ctx, req.Prompt+"\n\n"+repoContext, 8192, req.Log)
}

// Complete sends a prompt as it is, with nothing added, and returns the reply.
func (o OpenAI) Complete(ctx context.Context, prompt string, lg *Log) (string, error) {
	return o.send(ctx, prompt, 4096, lg)
}

func (o OpenAI) send(ctx context.Context, content string, maxTokens int, lg *Log) (string, error) {
	if o.Model == "" {
		return "", errors.New("the openai backend needs a model (-model or DIFFORA_MODEL)")
	}
	body, _ := json.Marshal(map[string]any{
		"model":      o.Model,
		"max_tokens": maxTokens,
		"messages": []map[string]string{
			{"role": "user", "content": content},
		},
	})
	base := o.BaseURL
	if base == "" {
		base = DefaultOpenAIBaseURL
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	if o.Key != "" {
		hr.Header.Set("Authorization", "Bearer "+o.Key)
	}
	hr.Header.Set("content-type", "application/json")
	client := o.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	lg.Printf("POST %s model=%s request=%d bytes", hr.URL, o.Model, len(body))
	began := time.Now()
	resp, err := client.Do(hr)
	if err != nil {
		return "", fmt.Errorf("API request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	lg.Printf("HTTP %s in %s (%d bytes)", resp.Status, time.Since(began).Round(time.Millisecond), len(raw))
	if resp.StatusCode != http.StatusOK {
		lg.Block("API error body", string(raw))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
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
	for _, c := range parsed.Choices {
		out.WriteString(c.Message.Content)
	}
	if out.Len() == 0 {
		return "", fmt.Errorf("API reply had no text")
	}
	return out.String(), nil
}
