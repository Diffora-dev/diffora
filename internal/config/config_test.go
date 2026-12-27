package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, File)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestMissingFileGivesDefaults(t *testing.T) {
	c, err := Load(t.TempDir())
	if err != nil || c != Default() {
		t.Fatalf("%v %+v", err, c)
	}
}

func TestLoadValues(t *testing.T) {
	c, err := Load(put(t, "logging:\n  enabled: false\n  dir: /var/log/diffora # where\n"))
	if err != nil || c.LogEnabled || c.LogDir != "/var/log/diffora" {
		t.Fatalf("%v %+v", err, c)
	}
	c, err = Load(put(t, "logging:\n  dir: build/logs\n"))
	if err != nil || !c.LogEnabled || c.LogDir != "build/logs" {
		t.Fatalf("%v %+v", err, c)
	}
}

func TestBadConfig(t *testing.T) {
	for body, want := range map[string]string{
		"logging:\n  enabled: maybe\n": "true or false",
		"logging:\n  path: x\n":        "unknown key \"path\"",
		"loging:\n  dir: x\n":          "unknown key \"loging\"",
		"logging:\n  dir:\n":           "",
		"logging: yes\n":               "must contain",
	} {
		_, err := Load(put(t, body))
		if body == "logging:\n  dir:\n" {
			// empty value parses as something other than a scalar string; any error is fine
			if err == nil {
				t.Errorf("%q: want an error", body)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

func TestResolveLogDir(t *testing.T) {
	c := Config{LogDir: "a/b"}
	if d, _ := c.ResolveLogDir("/repo"); d != "/repo/a/b" {
		t.Error(d)
	}
	c.LogDir = "/abs"
	if d, _ := c.ResolveLogDir("/repo"); d != "/abs" {
		t.Error(d)
	}
	c.LogDir = "~/logs"
	home, _ := os.UserHomeDir()
	if d, _ := c.ResolveLogDir("/repo"); d != filepath.Join(home, "logs") {
		t.Error(d)
	}
}

func TestTelemetrySectionStillLoads(t *testing.T) {
	c, err := Load(put(t, "telemetry:\n  enabled: true\nlogging:\n  enabled: false\n"))
	if err != nil || c.LogEnabled {
		t.Fatalf("%v %+v", err, c)
	}
	if _, err := Load(put(t, "telemetry:\n  endpoint: x\n")); err == nil {
		t.Error("unknown telemetry key accepted")
	}
	if _, err := Load(put(t, "telemetry:\n  enabled: maybe\n")); err == nil {
		t.Error("bad telemetry value accepted")
	}
}

func TestMetricsConfig(t *testing.T) {
	if !Default().MetricsEnabled {
		t.Error("metrics should default to on")
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".diffora"), 0o755)
	os.WriteFile(filepath.Join(dir, File), []byte("metrics:\n  enabled: false\n"), 0o644)
	c, err := Load(dir)
	if err != nil || c.MetricsEnabled {
		t.Errorf("%+v %v", c, err)
	}
	os.WriteFile(filepath.Join(dir, File), []byte("metrics:\n  dir: x\n"), 0o644)
	if _, err := Load(dir); err == nil {
		t.Error("unknown key under metrics should fail")
	}
}

func TestReviewSection(t *testing.T) {
	dir := t.TempDir()
	write := func(body string) {
		if err := os.MkdirAll(filepath.Join(dir, ".diffora"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, File), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ := Load(dir); c.ReviewBackend != "auto" {
		t.Errorf("default backend = %q", c.ReviewBackend)
	}
	write("review:\n  backend: codex\n  model: gpt-x\n")
	c, err := Load(dir)
	if err != nil || c.ReviewBackend != "codex" || c.ReviewModel != "gpt-x" {
		t.Errorf("got %+v, %v", c, err)
	}
	write("review:\n  backend: gemini\n")
	if _, err := Load(dir); err == nil {
		t.Error("bad backend should be an error")
	}
	write("review:\n  nope: 1\n")
	if _, err := Load(dir); err == nil {
		t.Error("unknown key should be an error")
	}
}

func TestLLMSection(t *testing.T) {
	if c := Default(); c.Backend != "auto" || c.Model != "" {
		t.Errorf("defaults: %+v", c)
	}
	c, err := Load(put(t, "llm:\n  backend: openai\n  model: m-1\n"))
	if err != nil || c.Backend != "openai" || c.Model != "m-1" || c.ReviewBackend != "auto" {
		t.Errorf("got %+v, %v", c, err)
	}
	for body, want := range map[string]string{
		"llm:\n  backend: codex\n": "backend must be auto, claude, api or openai",
		// A repo must not choose where the user's key and prompts go.
		"llm:\n  base_url: https://example.com/v1\n": "unknown key \"base_url\"",
		"llm:\n  key: x\n":                           "unknown key \"key\"",
	} {
		if _, err := Load(put(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}
