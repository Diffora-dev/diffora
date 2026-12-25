package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// OpenAIBaseURL is used when no base URL is given.
const OpenAIBaseURL = "https://api.openai.com/v1"

// OpenAI reaches any server that speaks the OpenAI chat completions API:
// OpenAI itself, Ollama, vLLM or a gateway.
type OpenAI struct {
	Key     string // may be empty; local servers often need none
	Model   string
	BaseURL string // up to and including the version, as in OpenAIBaseURL
	Client  *http.Client
}

func (o OpenAI) Name() string { return "OpenAI-compatible API (" + o.Model + ")" }

func (o OpenAI) endpoint() (*url.URL, error) {
	base := o.BaseURL
	if base == "" {
		base = OpenAIBaseURL
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		// The value is not repeated, since a URL can carry a password.
		return nil, errors.New("the base URL must look like " + OpenAIBaseURL)
	}
	return u.JoinPath("chat/completions"), nil
}

// Check reports a base URL that cannot work, without sending anything.
func (o OpenAI) Check() error {
	_, err := o.endpoint()
	return err
}

func (o OpenAI) Complete(ctx context.Context, req Request) (string, error) {
	u, err := o.endpoint()
	if err != nil {
		return "", err
	}
	prompt, err := req.promptWithContext()
	if err != nil {
		return "", err
	}
	// No token limit is sent: servers disagree on the field's name
	// (max_tokens or max_completion_tokens) and some reject the other one.
	body, err := json.Marshal(map[string]any{
		"model":    o.Model,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	})
	if err != nil {
		return "", err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	hr.Header.Set("Content-Type", "application/json")
	if o.Key != "" {
		hr.Header.Set("Authorization", "Bearer "+o.Key)
	}
	client := o.Client
	if client == nil {
		// Local models can take many minutes on a big prompt. Callers that
		// need an answer sooner set a deadline on ctx.
		client = &http.Client{Timeout: 30 * time.Minute}
	}
	req.Log.Printf("POST %s model=%s request=%d bytes", u.Redacted(), o.Model, len(body))
	began := time.Now()
	resp, err := client.Do(hr)
	if err != nil {
		return "", fmt.Errorf("API request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("cannot read the API reply: %w", err)
	}
	req.Log.Printf("HTTP %s in %s (%d bytes)", resp.Status, time.Since(began).Round(time.Millisecond), len(raw))

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	jsonErr := json.Unmarshal(raw, &parsed)
	if resp.StatusCode != http.StatusOK {
		req.Log.Block("API error body", string(raw))
		msg := parsed.Error.Message
		if msg == "" {
			msg = tail(string(raw), 300)
		}
		if resp.StatusCode == http.StatusNotFound {
			msg += " (check the model name and the base URL, which usually ends in /v1)"
		}
		return "", fmt.Errorf("API returned %s: %s", resp.Status, msg)
	}
	if jsonErr != nil {
		return "", errors.New("API reply was not a chat completion; check the base URL, which usually ends in /v1")
	}
	if len(parsed.Choices) == 0 || parsed.Choices[0].Message.Content == "" {
		return "", errors.New("API reply had no text")
	}
	if parsed.Choices[0].FinishReason == "length" {
		return "", errors.New("API reply was cut off at the model's token limit")
	}
	return parsed.Choices[0].Message.Content, nil
}
