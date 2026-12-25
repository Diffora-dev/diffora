package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// openAIServer answers every request with status and body, and records the last one.
func openAIServer(t *testing.T, status int, body string) (base string, last *http.Request, sent map[string]any) {
	t.Helper()
	last, sent = &http.Request{}, map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*last = *r
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1", last, sent
}

const openAIReply = `{"choices":[{"message":{"role":"assistant","content":"REPLY"},"finish_reason":"stop"}]}`

func TestOpenAISendsAChatCompletion(t *testing.T) {
	base, last, sent := openAIServer(t, 200, openAIReply)
	for _, b := range []string{base, base + "/"} {
		reply, err := OpenAI{Key: "sk-test", Model: "m-1", BaseURL: b}.Complete(context.Background(), Request{Prompt: "PROMPT"})
		if err != nil || reply != "REPLY" {
			t.Fatalf("reply %q, err %v", reply, err)
		}
		if last.Method != http.MethodPost || last.URL.Path != "/v1/chat/completions" || last.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("%s %s auth=%q", last.Method, last.URL.Path, last.Header.Get("Authorization"))
		}
		msg := sent["messages"].([]any)[0].(map[string]any)
		if sent["model"] != "m-1" || msg["role"] != "user" || msg["content"] != "PROMPT" {
			t.Errorf("sent %v", sent)
		}
	}
}

func TestOpenAIWithoutAKeySendsNoAuthorization(t *testing.T) {
	base, last, _ := openAIServer(t, 200, openAIReply)
	if _, err := (OpenAI{Model: "m", BaseURL: base}).Complete(context.Background(), Request{Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := last.Header["Authorization"]; ok {
		t.Errorf("sent Authorization %q", last.Header.Get("Authorization"))
	}
}

func TestOpenAIExploreSendsRepoContext(t *testing.T) {
	base, _, sent := openAIServer(t, 200, openAIReply)
	if _, err := (OpenAI{Model: "m", BaseURL: base}).Complete(context.Background(), Request{Prompt: "PROMPT", Dir: newRepo(t), Explore: true}); err != nil {
		t.Fatal(err)
	}
	c := sent["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.HasPrefix(c, "PROMPT") || !strings.Contains(c, "src/payments/client.py") || !strings.Contains(c, "# Store") {
		t.Errorf("message should carry the prompt, tree and key files:\n%s", c)
	}
}

func TestOpenAIBadReplies(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"error message", 401, `{"error":{"message":"bad key"}}`, "401 Unauthorized: bad key"},
		{"plain text error", 502, "upstream down", "upstream down"},
		{"not found", 404, `{"error":{"message":"no such model"}}`, "no such model (check the model name and the base URL"},
		{"web page", 200, "<html>hello</html>", "check the base URL"},
		{"no choices", 200, `{"choices":[]}`, "no text"},
		{"null content", 200, `{"choices":[{"message":{"content":null},"finish_reason":"stop"}]}`, "no text"},
		{"cut off", 200, `{"choices":[{"message":{"content":"half"},"finish_reason":"length"}]}`, "token limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, _, _ := openAIServer(t, tc.status, tc.body)
			reply, err := OpenAI{Key: "sk-secret", Model: "m", BaseURL: base}.Complete(context.Background(), Request{Prompt: "p"})
			if err == nil || !strings.Contains(err.Error(), tc.want) || reply != "" {
				t.Fatalf("reply %q, err %v, want %q", reply, err, tc.want)
			}
			if strings.Contains(err.Error(), "sk-secret") {
				t.Error("the key must never appear in errors")
			}
		})
	}
}

func TestOpenAICheck(t *testing.T) {
	for _, ok := range []string{"", "http://localhost:11434/v1", "https://gw.example.com/openai/v1/"} {
		if err := (OpenAI{BaseURL: ok}).Check(); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"localhost:11434/v1", "example.com/v1", "ftp://example.com", "http://", "http://u:hunter2@bad host"} {
		err := OpenAI{BaseURL: bad}.Check()
		if err == nil || !strings.Contains(err.Error(), OpenAIBaseURL) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestOpenAILogHidesURLPassword(t *testing.T) {
	base, _, _ := openAIServer(t, 200, openAIReply)
	var buf bytes.Buffer
	m := OpenAI{Model: "m", BaseURL: strings.Replace(base, "http://", "http://u:hunter2@", 1)}
	if _, err := m.Complete(context.Background(), Request{Prompt: "p", Log: NewLog(&buf)}); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); !strings.Contains(got, "POST http://u:xxxxx@") || strings.Contains(got, "hunter2") {
		t.Errorf("log:\n%s", got)
	}
}

func TestExploresAndWrittenBy(t *testing.T) {
	if Explores(API{}) || Explores(OpenAI{}) || !Explores(CLI{}) || !Explores(Codex{}) {
		t.Error("only the CLI backends explore the repo")
	}
	if got := WrittenBy(OpenAI{Model: "m-1"}); got != "m-1" {
		t.Errorf("written by %q", got)
	}
}
