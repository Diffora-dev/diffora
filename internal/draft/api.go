package draft

import (
	"bufio"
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
	return a.send(ctx, req.Prompt+"\n\n"+repoContext, 32768, true, "medium", req.Log)
}

// Complete sends a prompt as it is, with nothing added, and returns the reply.
func (a API) Complete(ctx context.Context, prompt string, lg *Log) (string, error) {
	return a.send(ctx, prompt, 4096, false, "", lg)
}

func (a API) ModelName() string { return a.model() }

func (a API) send(ctx context.Context, content string, maxTokens int, stream bool, effort string, lg *Log) (string, error) {
	req := Request{Log: lg}
	payload := map[string]any{
		"model":      a.model(),
		"max_tokens": maxTokens,
		"messages": []map[string]string{
			{"role": "user", "content": content},
		},
	}
	if stream {
		payload["stream"] = true
	}
	if effort != "" {
		payload["output_config"] = map[string]string{"effort": effort}
	}
	body, _ := json.Marshal(payload)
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
		// shortcut: no cap on the streamed body besides ctx, add an idle timeout if a stalled stream ever hangs a job
		client = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 5 * time.Minute}}
	}
	req.Log.Printf("POST %s model=%s request=%d bytes", hr.URL, a.model(), len(body))
	began := time.Now()
	resp, err := client.Do(hr)
	if err != nil {
		return "", fmt.Errorf("API request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		req.Log.Printf("HTTP %s in %s (%d bytes)", resp.Status, time.Since(began).Round(time.Millisecond), len(raw))
		req.Log.Block("API error body", string(raw))
		var parsed struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &parsed)
		msg := parsed.Error.Message
		if msg == "" {
			msg = tail(string(raw), 300)
		}
		return "", fmt.Errorf("API returned %s: %s", resp.Status, msg)
	}
	text, stopReason, n, err := readReply(resp.Body)
	req.Log.Printf("HTTP %s in %s (%d bytes)", resp.Status, time.Since(began).Round(time.Millisecond), n)
	if err != nil {
		return "", err
	}
	if text == "" {
		if stopReason != "" {
			return "", fmt.Errorf("API reply had no text (stop_reason=%s)", stopReason)
		}
		return "", fmt.Errorf("API reply was empty")
	}
	if stopReason == "refusal" {
		return "", fmt.Errorf("API refused the request (stop_reason=%s)", stopReason)
	}
	return text, nil
}

type countReader struct {
	r io.Reader
	n int
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func readReply(body io.Reader) (text, stopReason string, bytesRead int, err error) {
	cr := &countReader{r: io.LimitReader(body, 32<<20)}
	br := bufio.NewReader(cr)
	for {
		b, err := br.Peek(1)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return "", "", cr.n, nil
			}
			return "", "", cr.n, fmt.Errorf("API reply read failed: %w", err)
		}
		if b[0] == ' ' || b[0] == '\t' || b[0] == '\r' || b[0] == '\n' {
			_, _ = br.ReadByte()
			continue
		}
		if b[0] == '{' {
			raw, err := io.ReadAll(br)
			if err != nil {
				return "", "", cr.n, fmt.Errorf("API reply read failed: %w", err)
			}
			var parsed struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
				StopReason string `json:"stop_reason"`
			}
			if err := json.Unmarshal(raw, &parsed); err != nil {
				return "", "", cr.n, fmt.Errorf("API reply invalid JSON: %w", err)
			}
			var out strings.Builder
			for _, c := range parsed.Content {
				if c.Type == "text" {
					out.WriteString(c.Text)
				}
			}
			return out.String(), parsed.StopReason, cr.n, nil
		}
		break
	}
	text, stopReason, err = readSSE(br)
	return text, stopReason, cr.n, err
}

func readSSE(r io.Reader) (text, stopReason string, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	var out strings.Builder
	var data []string
	var sawStop bool
	flush := func() error {
		if len(data) == 0 {
			return nil
		}
		payload := strings.Join(data, "\n")
		data = data[:0]
		var ev struct {
			Type  string `json:"type"`
			Delta struct {
				Type       string `json:"type"`
				Text       string `json:"text"`
				StopReason string `json:"stop_reason"`
			} `json:"delta"`
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(payload), &ev) != nil {
			return nil
		}
		switch ev.Type {
		case "content_block_delta":
			if ev.Delta.Type == "text_delta" {
				out.WriteString(ev.Delta.Text)
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				stopReason = ev.Delta.StopReason
			}
		case "message_stop":
			sawStop = true
		case "error":
			msg := ev.Error.Message
			if msg == "" {
				msg = payload
			}
			if ev.Error.Type != "" {
				return fmt.Errorf("API error (%s): %s", ev.Error.Type, msg)
			}
			return fmt.Errorf("API error: %s", msg)
		}
		return nil
	}
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if err := flush(); err != nil {
				return "", stopReason, err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if val, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(val, " "))
		}
	}
	if err := sc.Err(); err != nil {
		return "", stopReason, fmt.Errorf("API stream read failed: %w", err)
	}
	if err := flush(); err != nil {
		return "", stopReason, err
	}
	if !sawStop && stopReason == "" {
		return "", stopReason, fmt.Errorf("API stream ended before message_stop")
	}
	return out.String(), stopReason, nil
}
