package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func scriptClaude(t *testing.T, body string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestInitKeepsDraftWhenReviewTimesOut(t *testing.T) {
	dir := initRepo(t)
	bin := scriptClaude(t, `[ -f "$0.called" ] && exec sleep 60
touch "$0.called"
cat <<'EOF'
`+"```yaml\n"+stationFile+"hide: [\".diffora/**\"]\n```\nEOF\n")
	var out, errw bytes.Buffer
	code := run([]string{"init", "-C", dir, "-backend", "claude", "-claude-bin", bin, "-review-backend", "same", "-timeout", "3s"}, &out, &errw)
	if code != 0 || !strings.Contains(errw.String(), "keeping the first draft") {
		t.Fatalf("exit %d, stderr %q", code, errw.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".diffora", "stations.yaml")); err != nil {
		t.Error(err)
	}
}

func TestInitTimesOut(t *testing.T) {
	for name, body := range map[string]string{
		"never replies":           "exec sleep 60\n",
		"child keeps output open": "sleep 60 &\nwait\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := initRepo(t)
			var out, errw bytes.Buffer
			began := time.Now()
			code := run([]string{"init", "-C", dir, "-backend", "claude", "-claude-bin", scriptClaude(t, body), "-review-backend", "none", "-timeout", "1s"}, &out, &errw)
			if took := time.Since(began); took > 30*time.Second {
				t.Errorf("took %s", took)
			}
			if code != 2 || !strings.Contains(errw.String(), "drafting timed out after 1s") || !strings.Contains(errw.String(), "-timeout") {
				t.Errorf("exit %d, stderr %q", code, errw.String())
			}
			if f, _ := filepath.Glob(filepath.Join(dir, ".diffora", "stations*")); len(f) != 0 {
				t.Errorf("wrote %v", f)
			}
		})
	}
}
