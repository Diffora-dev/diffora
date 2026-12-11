package ai

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/ai/draft"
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
	drafter := draft.CLI{}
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
