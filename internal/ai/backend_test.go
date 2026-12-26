package ai

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/llm"
)

func fakeClaude(t *testing.T, reply string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "claude")
	body := "#!/bin/sh\ncat <<'EOF'\n```yaml\n" + reply + "```\nEOF\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestPickBackend(t *testing.T) {
	bin := fakeClaude(t, "x")
	if _, err := PickBackend("api", "", "", bin); err == nil {
		t.Error("api without a key should fail")
	}
	if _, err := PickBackend("claude", "", "", "no-such-claude-binary"); err == nil {
		t.Error("claude with a missing binary should fail")
	}
	if _, err := PickBackend("auto", "", "", "no-such-claude-binary"); err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY") {
		t.Errorf("auto with nothing available: %v", err)
	}
	b, err := PickBackend("auto", "sk-x", "", bin)
	if err != nil || b.Name() == (draftCLIName()) {
		t.Errorf("auto with a key should use the API: %v %v", b, err)
	}
	b, err = PickBackend("auto", "", "", bin)
	if err != nil || b.Name() != draftCLIName() {
		t.Errorf("auto without a key should use the CLI: %v %v", b, err)
	}
	if _, err := PickBackend("nope", "", "", bin); err == nil {
		t.Error("unknown backend should fail")
	}
}

func draftCLIName() string { return "claude CLI" }

func TestPickReviewer(t *testing.T) {
	drafter := llm.CLI{}
	ok := func(string) error { return nil }
	bad := func(string) error { return errors.New("Codex is not logged in; run `codex login`") }
	if r, note, err := PickReviewer("auto", drafter, "", "codex", ok); err != nil || note != "" || r.Name() != "Codex CLI" {
		t.Errorf("auto ready: %v %q %v", r, note, err)
	}
	if r, note, err := PickReviewer("auto", drafter, "", "codex", bad); err != nil || r.Name() != drafter.Name() || !strings.Contains(note, "not logged in") {
		t.Errorf("auto not ready should fall back with a note: %v %q %v", r, note, err)
	}
	if _, _, err := PickReviewer("codex", drafter, "", "codex", bad); err == nil || !strings.Contains(err.Error(), "codex login") {
		t.Errorf("codex not ready should fail: %v", err)
	}
	if r, _, err := PickReviewer("none", drafter, "", "codex", bad); err != nil || r != nil {
		t.Errorf("none: %v %v", r, err)
	}
	if _, _, err := PickReviewer("bogus", drafter, "", "codex", ok); err == nil {
		t.Error("unknown name should fail")
	}
}

func TestPickOpenAI(t *testing.T) {
	for _, tc := range []struct {
		name, key, base, model, envModel string
		wantErr                          string
	}{
		{name: "key only", key: "sk-x", model: "m"},
		{name: "local server without a key", base: "http://localhost:11434/v1", model: "m"},
		{name: "model from the environment", key: "sk-x", envModel: "m"},
		{name: "nothing set", model: "m", wantErr: "OPENAI_API_KEY"},
		{name: "bad URL", key: "sk-x", base: "localhost:11434", model: "m", wantErr: "bad OPENAI_BASE_URL"},
		{name: "no model", key: "sk-x", wantErr: "-model"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OPENAI_API_KEY", tc.key)
			t.Setenv("OPENAI_BASE_URL", tc.base)
			t.Setenv("DIFFORA_MODEL", tc.envModel)
			b, err := PickBackend("openai", "", tc.model, "no-such-claude-binary")
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if want := (llm.OpenAI{Key: tc.key, BaseURL: tc.base, Model: "m"}); err != nil || b != want {
				t.Fatalf("got %+v, %v", b, err)
			}
		})
	}
}

func TestAutoNeverPicksOpenAI(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-x")
	t.Setenv("OPENAI_BASE_URL", "http://localhost:11434/v1")
	if b, err := PickBackend("auto", "", "m", "no-such-claude-binary"); err == nil {
		t.Errorf("auto picked %s", b.Name())
	}
	if b, err := PickBackend("auto", "", "m", fakeClaude(t, "x")); err != nil || b.Name() != draftCLIName() {
		t.Errorf("auto should still use the CLI: %v %v", b, err)
	}
}
