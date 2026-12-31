package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitWithTheOpenAIBackend(t *testing.T) {
	var models []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		models = append(models, req.Model)
		reply := "```yaml\n" + stationFile + "hide: [\".diffora/**\"]\n```\n"
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": reply}}}})
	}))
	defer srv.Close()
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("DIFFORA_MODEL", "")
	t.Setenv("OPENAI_API_KEY", "sk-secret-123")
	t.Setenv("OPENAI_BASE_URL", srv.URL+"/v1")

	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write(t, dir, "src/payments/refund.py", "x")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")
	write(t, dir, ".diffora/config.yaml", "llm:\n  backend: openai\n  model: from-config\n")

	// The config picks the backend and model.
	var out, errw bytes.Buffer
	if code := run([]string{"init", "-C", dir, "-review-backend", "none"}, &out, &errw); code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, out.String(), errw.String())
	}
	if len(models) == 0 || models[0] != "from-config" {
		t.Errorf("models asked for: %v", models)
	}
	if s := out.String(); !strings.Contains(s, "drafted with OpenAI-compatible API (from-config)") || !strings.Contains(s, "could not explore the repo") {
		t.Errorf("summary:\n%s", s)
	}
	logs, _ := filepath.Glob(filepath.Join(dir, ".diffora", "logs", "*.log"))
	if len(logs) != 1 {
		t.Fatalf("logs: %v", logs)
	}
	if b, _ := os.ReadFile(logs[0]); strings.Contains(string(b), "sk-secret-123") {
		t.Error("the key is in the log")
	}

	// -model beats the config.
	models = nil
	if code := run([]string{"init", "-C", dir, "-force", "-review-backend", "none", "-model", "from-flag"}, &out, &errw); code != 0 || len(models) == 0 || models[0] != "from-flag" {
		t.Errorf("exit %d, models %v: %s", code, models, errw.String())
	}

	// -backend beats the config, and the config's model does not follow it.
	models = nil
	errw.Reset()
	if code := run([]string{"init", "-C", dir, "-force", "-review-backend", "none", "-backend", "openai"}, &out, &errw); code != 2 || len(models) != 0 || !strings.Contains(errw.String(), "llm.model in .diffora/config.yaml is read only without -backend") {
		t.Errorf("exit %d, models %v: %s", code, models, errw.String())
	}
	if code := run([]string{"init", "-C", dir, "-force", "-review-backend", "none", "-backend", "claude", "-claude-bin", fakeClaude(t, stationFile)}, &out, &errw); len(models) != 0 {
		t.Errorf("exit %d: -backend claude called the config's backend", code)
	}
}

func TestModelDefaultsToTheEnvironment(t *testing.T) {
	t.Setenv("DIFFORA_MODEL", "from-env")
	for _, cmd := range []string{"init", "map", "view", "serve"} {
		var out, errw bytes.Buffer
		run([]string{cmd, "-h"}, &out, &errw)
		if s := out.String() + errw.String(); !strings.Contains(s, `(default "from-env")`) {
			t.Errorf("%s does not read DIFFORA_MODEL into -model:\n%s", cmd, s)
		}
	}
}

func TestServeBackendDefaultsToTheEnvironment(t *testing.T) {
	for env, want := range map[string]string{"": "auto", "openai": "openai"} {
		t.Setenv("DIFFORA_BACKEND", env)
		var out, errw bytes.Buffer
		run([]string{"serve", "-h"}, &out, &errw)
		if s := out.String() + errw.String(); !strings.Contains(s, `(default "`+want+`")`) {
			t.Errorf("DIFFORA_BACKEND=%q: want -backend to default to %q:\n%s", env, want, s)
		}
	}
}
