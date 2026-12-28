package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
	"github.com/Diffora-dev/diffora/web/page"
)

const stationFile = `stations:
  - {id: payments, name: Payments, files: ["src/payments/**"]}
  - {id: stripe,   name: Stripe}
edges:
  - {from: payments, to: stripe, label: creates charge}
`

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckAgainstGitRepo(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write(t, dir, "src/payments/refund.py", "x")
	write(t, dir, "src/refunds/new.py", "x") // owned by no station
	write(t, dir, ".diffora/stations.yaml", stationFile)
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")

	var out, errw bytes.Buffer
	code := run([]string{"check", "-C", dir}, &out, &errw)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q, stdout %q", code, errw.String(), out.String())
	}
	s := out.String()
	if !strings.Contains(s, "0 errors, 2 warnings") { // src/refunds/new.py and .diffora/stations.yaml itself
		t.Errorf("unexpected summary:\n%s", s)
	}
	if !strings.Contains(s, "unowned-file") || !strings.Contains(s, "src/refunds/new.py") {
		t.Errorf("want unowned warning:\n%s", s)
	}

	// An error exits 1: break the file at the explicit commit.
	write(t, dir, ".diffora/stations.yaml", strings.Replace(stationFile, "to: stripe", "to: strpe", 1))
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "break")
	out.Reset()
	if code := run([]string{"check", "-C", dir}, &out, &errw); code != 1 {
		t.Errorf("exit %d, want 1:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "unresolved-ref") {
		t.Errorf("want unresolved-ref:\n%s", out.String())
	}
	// The earlier commit is still fine.
	out.Reset()
	if code := run([]string{"check", "-C", dir, "-sha", "HEAD~1"}, &out, &errw); code != 0 {
		t.Errorf("HEAD~1: exit %d:\n%s", code, out.String())
	}
}

func TestMissingFile(t *testing.T) {
	var out, errw bytes.Buffer
	if code := run([]string{"check", "-C", t.TempDir(), "-files-from", os.DevNull}, &out, &errw); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

func TestUsage(t *testing.T) {
	var out, errw bytes.Buffer
	if code := run(nil, &out, &errw); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

func fakeClaude(t *testing.T, reply string) string {
	t.Helper()
	return scriptClaude(t, "cat <<'EOF'\n```yaml\n"+reply+"```\nEOF\n")
}

func TestInitWritesAndChecksDraft(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write(t, dir, "src/payments/refund.py", "x")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")

	draftYAML := stationFile + "hide: [\".diffora/**\"]\n"
	bin := fakeClaude(t, draftYAML)
	var out, errw bytes.Buffer
	if code := run([]string{"init", "-C", dir, "-backend", "claude", "-claude-bin", bin}, &out, &errw); code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, out.String(), errw.String())
	}
	written, err := os.ReadFile(filepath.Join(dir, ".diffora", "stations.yaml"))
	if err != nil || !strings.Contains(string(written), "id: payments") {
		t.Fatalf("file not written: %v %q", err, written)
	}
	if !strings.Contains(out.String(), "Wrote .diffora/stations.yaml: 2 stations, 1 edges") {
		t.Errorf("summary:\n%s", out.String())
	}
	if !strings.Contains(errw.String(), "diffora: stage: layout\n") {
		t.Errorf("no layout stage line: %q", errw.String())
	}

	// A second run refuses to overwrite, unless forced.
	out.Reset()
	errw.Reset()
	if code := run([]string{"init", "-C", dir, "-backend", "claude", "-claude-bin", bin}, &out, &errw); code != 2 || !strings.Contains(errw.String(), "-force") {
		t.Errorf("exit %d, stderr %q", code, errw.String())
	}
	if code := run([]string{"init", "-C", dir, "-force", "-backend", "claude", "-claude-bin", bin}, &out, &errw); code != 0 {
		t.Errorf("forced run exit %d", code)
	}
}

func TestInitWithBadDraftExits1(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write(t, dir, "src/payments/refund.py", "x")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")
	bin := fakeClaude(t, strings.Replace(stationFile, "to: stripe", "to: strpe", 1))
	var out, errw bytes.Buffer
	if code := run([]string{"init", "-C", dir, "-backend", "claude", "-claude-bin", bin}, &out, &errw); code != 1 {
		t.Errorf("exit %d\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "still has errors") {
		t.Errorf("want a warning about remaining errors:\n%s", out.String())
	}
	// The broken draft must not sit where every other command would load it.
	if _, err := os.Stat(filepath.Join(dir, ".diffora", "stations.yaml")); err == nil {
		t.Errorf("a draft with errors was written to stations.yaml")
	}
	if _, err := os.Stat(filepath.Join(dir, ".diffora", "stations.draft.yaml")); err != nil {
		t.Errorf("the draft was not saved beside it: %v", err)
	}
}

func TestInitWritesRunLog(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write(t, dir, "src/payments/refund.py", "x")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")
	bin := fakeClaude(t, stationFile+"hide: [\".diffora/**\"]\n")

	var out, errw bytes.Buffer
	if code := run([]string{"init", "-C", dir, "-backend", "claude", "-claude-bin", bin}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	logs, _ := filepath.Glob(filepath.Join(dir, ".diffora", "logs", "init-*.log"))
	if len(logs) != 1 {
		t.Fatalf("want one log, got %v", logs)
	}
	body, _ := os.ReadFile(logs[0])
	for _, want := range []string{"prompt, round 1", "reply, round 1", "checked the draft"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("log lacks %q", want)
		}
	}
	gi, err := os.ReadFile(filepath.Join(dir, ".diffora", "logs", ".gitignore"))
	if err != nil || strings.TrimSpace(string(gi)) != "*" {
		t.Errorf("gitignore: %v %q", err, gi)
	}
	if !strings.Contains(out.String(), "Run log: ") || !strings.Contains(errw.String(), "Logging to ") {
		t.Errorf("log path not printed:\n%s\n%s", out.String(), errw.String())
	}
}

func TestInitNoLog(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write(t, dir, "src/payments/refund.py", "x")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")
	bin := fakeClaude(t, stationFile+"hide: [\".diffora/**\"]\n")
	var out, errw bytes.Buffer
	if code := run([]string{"init", "-C", dir, "-no-log", "-backend", "claude", "-claude-bin", bin}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".diffora", "logs")); err == nil {
		t.Error("logs dir created despite -no-log")
	}
}

func initRepo(t *testing.T) string {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write(t, dir, "src/payments/refund.py", "x")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")
	return dir
}

func TestInitLogConfig(t *testing.T) {
	bin := fakeClaude(t, stationFile+"hide: [\".diffora/**\"]\n")
	args := func(dir string, extra ...string) []string {
		return append([]string{"init", "-C", dir, "-backend", "claude", "-claude-bin", bin}, extra...)
	}

	// config: custom dir
	dir := initRepo(t)
	write(t, dir, ".diffora/config.yaml", "logging:\n  dir: out/diffora-logs\n")
	var out, errw bytes.Buffer
	if code := run(args(dir), &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if l, _ := filepath.Glob(filepath.Join(dir, "out", "diffora-logs", "init-*.log")); len(l) != 1 {
		t.Errorf("custom dir: %v", l)
	}

	// config: disabled
	dir = initRepo(t)
	write(t, dir, ".diffora/config.yaml", "logging:\n  enabled: false\n")
	out.Reset()
	errw.Reset()
	if code := run(args(dir), &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".diffora", "logs")); err == nil {
		t.Error("logged although disabled in config")
	}

	// flag -log-dir overrides the config
	other := t.TempDir()
	out.Reset()
	errw.Reset()
	if code := run(args(dir, "-force", "-log-dir", other), &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if l, _ := filepath.Glob(filepath.Join(other, "init-*.log")); len(l) != 1 {
		t.Errorf("-log-dir: %v", l)
	}

	// bad config is an error
	dir = initRepo(t)
	write(t, dir, ".diffora/config.yaml", "logging:\n  enabled: maybe\n")
	out.Reset()
	errw.Reset()
	if code := run(args(dir), &out, &errw); code != 2 || !strings.Contains(errw.String(), "true or false") {
		t.Errorf("exit %d: %s", code, errw.String())
	}
}

func TestMatchPR(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "src/payments/refund.py", "x")
	write(t, dir, "src/payments/old.py", "x")
	write(t, dir, "docs/readme.md", "x")
	write(t, dir, ".diffora/stations.yaml", stationFile+"hide: [\"docs/**\", \".diffora/**\"]\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	write(t, dir, "src/payments/refund.py", "changed")
	write(t, dir, "src/payments/new.py", "x")
	write(t, dir, "tools/run.sh", "x")
	write(t, dir, "docs/readme.md", "changed")
	gitIn(t, dir, "rm", "-q", "src/payments/old.py")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "pr")

	var out, errw bytes.Buffer
	if code := run([]string{"match", "-C", dir, "-base", "main"}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	got := out.String()
	for _, want := range []string{"main...HEAD: 5 files changed (1 hidden)", "1 of 2 stations touched", "payments", "3 files", "M src/payments/refund.py", "D src/payments/old.py", "A src/payments/new.py", "Unowned", "A tools/run.sh"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}

	out.Reset()
	if code := run([]string{"match", "-C", dir, "-base", "main", "-json"}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	var rep struct {
		Stations []struct {
			ID      string
			Changes []struct{ Path, Status string }
		}
		Unowned []struct{ Path string }
		Hidden  int
		Total   int
	}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("bad json: %v\n%s", err, out.String())
	}
	if rep.Total != 5 || rep.Hidden != 1 || len(rep.Stations) != 2 || len(rep.Stations[0].Changes) != 3 || len(rep.Unowned) != 1 {
		t.Errorf("json: %+v", rep)
	}
}

func TestMatchErrors(t *testing.T) {
	var out, errw bytes.Buffer
	if code := run([]string{"match"}, &out, &errw); code != 2 || !strings.Contains(errw.String(), "-base") {
		t.Errorf("no base: %d %q", code, errw.String())
	}
	dir := initRepo(t) // has no station file
	errw.Reset()
	if code := run([]string{"match", "-C", dir, "-base", "HEAD"}, &out, &errw); code != 2 || !strings.Contains(errw.String(), "cannot read") {
		t.Errorf("no station file: %d %q", code, errw.String())
	}
	write(t, dir, ".diffora/stations.yaml", "stations: [oops")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "bad")
	errw.Reset()
	if code := run([]string{"match", "-C", dir, "-base", "HEAD~1"}, &out, &errw); code != 2 || !strings.Contains(errw.String(), "diffora check") {
		t.Errorf("invalid station file: %d %q", code, errw.String())
	}
}

func TestMatchUsesUncommittedStationFile(t *testing.T) {
	dir := initRepo(t)
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	write(t, dir, "src/payments/refund.py", "changed")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "pr")
	write(t, dir, ".diffora/stations.yaml", stationFile+"hide: [\".diffora/**\"]\n") // on disk only

	var out, errw bytes.Buffer
	if code := run([]string{"match", "-C", dir, "-base", "HEAD~1"}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if !strings.Contains(errw.String(), "not committed") || !strings.Contains(out.String(), "M src/payments/refund.py") {
		t.Errorf("stderr %q stdout %q", errw.String(), out.String())
	}
	// An explicit -stations-rev never falls back to the disk.
	errw.Reset()
	if code := run([]string{"match", "-C", dir, "-base", "HEAD~1", "-stations-rev", "HEAD"}, &out, &errw); code != 2 {
		t.Errorf("exit %d", code)
	}
}

func TestMatchEmitsNothingWhenNoDiff(t *testing.T) {
	dir := initRepo(t)
	write(t, dir, ".diffora/stations.yaml", stationFile+"hide: [\".diffora/**\"]\n")
	for _, extra := range [][]string{nil, {"-json"}} {
		var out, errw bytes.Buffer
		args := append([]string{"match", "-C", dir, "-base", "HEAD"}, extra...)
		if code := run(args, &out, &errw); code != 0 {
			t.Fatalf("exit %d: %s", code, errw.String())
		}
		if out.Len() != 0 || !strings.Contains(errw.String(), "no files changed") {
			t.Errorf("%v: stdout %q stderr %q", extra, out.String(), errw.String())
		}
	}
}

func TestMapWritesPage(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "src/payments/refund.py", "x")
	write(t, dir, ".diffora/stations.yaml", stationFile+"hide: [\".diffora/**\"]\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	write(t, dir, "src/payments/refund.py", "changed")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "pr")

	target := filepath.Join(t.TempDir(), "pr.html")
	var out, errw bytes.Buffer
	if code := run([]string{"map", "-C", dir, "-no-route", "-base", "main", "-out", target}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	if strings.Contains(page, "__DIFFORA_DATA__") || !strings.Contains(page, "src/payments/refund.py") || !strings.Contains(out.String(), "wrote "+target) {
		t.Errorf("page or message wrong; out=%q", out.String())
	}

	// No diff: nothing is written, exit 0.
	os.Remove(target)
	out.Reset()
	errw.Reset()
	if code := run([]string{"map", "-C", dir, "-no-route", "-base", "HEAD", "-out", target}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if _, err := os.Stat(target); err == nil || !strings.Contains(errw.String(), "no files changed") {
		t.Errorf("no-diff: file written or no note: %q", errw.String())
	}

	// Missing -base.
	if code := run([]string{"map", "-C", dir}, &out, &errw); code != 2 {
		t.Errorf("missing -base: exit %d", code)
	}
}

func TestMapWritesStoriesFromAnLLM(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "src/payments/refund.py", "x")
	write(t, dir, ".diffora/stations.yaml", stationFile+"hide: [\".diffora/**\"]\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	write(t, dir, "src/payments/refund.py", "changed")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "pr")

	script := filepath.Join(t.TempDir(), "claude")
	calls := filepath.Join(t.TempDir(), "calls")
	reply := `{"stories":[{"title":"Refunds change","why":"Check the refund path.","files":["src/payments/refund.py"]}]}`
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho x >> "+calls+"\ncat <<'EOF'\n"+reply+"\nEOF\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	called := func() int { b, _ := os.ReadFile(calls); return strings.Count(string(b), "x") }
	target := filepath.Join(t.TempDir(), "pr.html")
	var out, errw bytes.Buffer
	args := []string{"map", "-C", dir, "-base", "main", "-out", target, "-backend", "claude", "-claude-bin", script}
	if code := run(args, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	b, _ := os.ReadFile(target)
	if !strings.Contains(string(b), `"stories":[{"title":"Refunds change"`) || !strings.Contains(errw.String(), "review route: 1 stops written by claude CLI") {
		t.Errorf("route missing: %q", errw.String())
	}
	if !strings.Contains(string(b), `"tour":{"file":".diffora/reviews/`) || !strings.Contains(errw.String(), "wrote the review") {
		t.Errorf("review file not reported: %q", errw.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".diffora", "stories")); err == nil {
		t.Error("a run wrote to .diffora/stories")
	}
	if r, w := strings.Index(errw.String(), "diffora: stage: reading\n"), strings.Index(errw.String(), "diffora: stage: route\n"); r < 0 || w < r {
		t.Errorf("want stage reading then route: %q", errw.String())
	}
	errw.Reset()
	if code := run(append(args, "-reviewer"), &out, &errw); code != 0 || strings.Contains(errw.String(), "stage: route") {
		t.Errorf("reviewer run: exit %d %q", code, errw.String())
	}
	errw.Reset()
	if code := run(args, &out, &errw); code != 0 || !strings.Contains(errw.String(), ".diffora/reviews/") || called() != 1 {
		t.Errorf("review file not used: exit %d calls %d %q", code, called(), errw.String())
	}
	stale := filepath.Join(dir, ".diffora", "stories")
	write(t, dir, ".diffora/stories/0123456789abcdef.json", `{"stories":[{"title":"Stale","why":"w","files":["src/payments/refund.py"]}]}`)
	os.RemoveAll(filepath.Join(dir, ".diffora", "reviews"))
	errw.Reset()
	if code := run(args, &out, &errw); code != 0 || called() != 2 || !strings.Contains(errw.String(), "1 stops written by") {
		t.Errorf("deleted review file must call the model again: exit %d calls %d %q", code, called(), errw.String())
	}
	if m, _ := filepath.Glob(filepath.Join(stale, "*")); len(m) != 1 {
		t.Errorf("nothing may write to .diffora/stories: %v", m)
	}
	os.WriteFile(script, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	// A failing LLM is a note, and the page is still written.
	os.RemoveAll(filepath.Join(dir, ".diffora", "stories"))
	os.RemoveAll(filepath.Join(dir, ".diffora", "reviews"))
	os.Remove(target)
	errw.Reset()
	if code := run(args, &out, &errw); code != 0 || !strings.Contains(errw.String(), "one stop per station") {
		t.Errorf("no fallback: exit %d %q", code, errw.String())
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("page not written after an LLM failure: %v", err)
	}
}

func TestInitRecordsMetricsAndStats(t *testing.T) {
	bin := fakeClaude(t, stationFile+"hide: [\".diffora/**\"]\n")
	dir := initRepo(t)
	var out, errw bytes.Buffer
	if code := run([]string{"init", "-C", dir, "-backend", "claude", "-claude-bin", bin}, &out, &errw); code != 0 {
		t.Fatalf("init exit %d: %s", code, errw.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".diffora", "metrics", "draft.yaml")); err != nil {
		t.Fatalf("draft not recorded: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".diffora", "metrics", ".gitignore")); string(b) != "*\n" {
		t.Errorf("metrics folder is not git-ignored: %q", b)
	}

	out.Reset()
	errw.Reset()
	if code := run([]string{"stats", "-C", dir}, &out, &errw); code != 0 || !strings.Contains(out.String(), "Edits since the draft: none. The file is exactly what init wrote.") {
		t.Fatalf("stats exit %d\nout: %s\nerr: %s", code, out.String(), errw.String())
	}

	// A human adds a station.
	p := filepath.Join(dir, ".diffora", "stations.yaml")
	b, _ := os.ReadFile(p)
	edited := strings.Replace(string(b), "stations:\n", "stations:\n  - {id: extra, name: Extra, files: [\"extra/**\"]}\n", 1)
	if edited == string(b) {
		t.Fatalf("test setup: could not edit %s", b)
	}
	os.WriteFile(p, []byte(edited), 0o644)
	out.Reset()
	if code := run([]string{"stats", "-C", dir, "-json"}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	var st struct {
		Changed bool
		Edits   struct{ Total int }
	}
	if err := json.Unmarshal(out.Bytes(), &st); err != nil || !st.Changed || st.Edits.Total < 1 {
		t.Errorf("%v %+v\n%s", err, st, out.String())
	}

	// metrics.enabled: false records nothing.
	dir2 := initRepo(t)
	write(t, dir2, ".diffora/config.yaml", "metrics:\n  enabled: false\n")
	if code := run([]string{"init", "-C", dir2, "-backend", "claude", "-claude-bin", bin}, &out, &errw); code != 0 {
		t.Fatalf("init exit %d: %s", code, errw.String())
	}
	if _, err := os.Stat(filepath.Join(dir2, ".diffora", "metrics")); err == nil {
		t.Error("metrics recorded although disabled")
	}
	errw.Reset()
	if code := run([]string{"stats", "-C", dir2}, &out, &errw); code != 2 || !strings.Contains(errw.String(), "no init run recorded") {
		t.Errorf("stats without record: %d %q", code, errw.String())
	}
}

func tourRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "one"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

func TestAddTourSavedEditedAndStale(t *testing.T) {
	dir := tourRepo(t)
	mk := func() match.Report {
		return match.Report{
			Base: "main", Head: "HEAD",
			Stations: []match.Station{{ID: "a", Name: "A", Changes: []repo.Change{{Path: "a/x.go", Status: "M"}}}},
		}
	}
	gen := func(r *match.Report) func() {
		return func() {
			r.Stories = []match.Story{{Title: "Step", Why: "w", Files: []string{"a/x.go"}}}
			r.Review = &match.Review{Summary: "s"}
		}
	}
	var errw bytes.Buffer

	// Author run: asks the LLM and saves the review.
	r := mk()
	addTour(&r, dir, "HEAD", false, false, gen(&r), &errw)
	if r.Tour == nil || r.Tour.File == "" || len(r.Stories) != 1 {
		t.Fatalf("author run: tour=%+v stories=%d out=%s", r.Tour, len(r.Stories), errw.String())
	}
	// The author edits it; the second author run does not call the LLM.
	m, _ := filepath.Glob(filepath.Join(dir, ".diffora", "reviews", "*.yaml"))
	if len(m) != 1 {
		t.Fatalf("review files = %v", m)
	}
	note := "was edited after it was generated"
	for _, reviewer := range []bool{false, true} {
		errw.Reset()
		r = mk()
		addTour(&r, dir, "HEAD", reviewer, false, func() { t.Error("an existing file must be used, not regenerated") }, &errw)
		if r.Tour == nil || r.Tour.Edited || strings.Contains(errw.String(), note) {
			t.Fatalf("unedited, reviewer=%v: %+v out=%s", reviewer, r.Tour, errw.String())
		}
	}
	b, _ := os.ReadFile(m[0])
	os.WriteFile(m[0], []byte(strings.Replace(string(b), `"Step"`, `"Edited step"`, 1)), 0o644)
	errw.Reset()
	r = mk()
	addTour(&r, dir, "HEAD", false, false, func() { t.Error("an existing file must be used, not regenerated") }, &errw)
	if r.Tour == nil || r.Stories[0].Title != "Edited step" || !r.Tour.Edited || !strings.Contains(errw.String(), note) {
		t.Fatalf("author after the edit: %+v %+v out=%s", r.Tour, r.Stories, errw.String())
	}
	errw.Reset()
	r = mk()
	addTour(&r, dir, "HEAD", true, false, nil, &errw)
	if r.Tour == nil || len(r.Stories) != 1 || r.Stories[0].Title != "Edited step" || !r.Tour.Edited || !strings.Contains(errw.String(), note) {
		t.Fatalf("a reviewer run shows the file as it is: %+v out=%s", r.Tour, errw.String())
	}
	// A new commit: the old tour is out of date.
	if out, err := exec.Command("git", "-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "two").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	errw.Reset()
	r = mk()
	addTour(&r, dir, "HEAD", true, false, nil, &errw)
	if len(r.Stories) != 0 || !strings.Contains(errw.String(), "the route is out of date") {
		t.Fatalf("stale: stories=%d out=%s", len(r.Stories), errw.String())
	}
}

func TestMapScansOncePerPRAndRescanForces(t *testing.T) {
	old := parsers.New
	parsers.New = func() lang.Parser { return fakeTS{} }
	defer func() { parsers.New = old }()

	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "src/payments/refund.ts", "x")
	write(t, dir, "src/ledger/book.ts", "x")
	write(t, dir, ".diffora/stations.yaml", `stations:
  - {id: payments, name: Payments, files: ["src/payments/**"]}
  - {id: ledger, name: Ledger, files: ["src/ledger/**"]}
edges:
  - {from: payments, to: ledger}
hide: [".diffora/**"]
`)
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	write(t, dir, "src/payments/refund.ts", "changed")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "pr")

	target := filepath.Join(t.TempDir(), "pr.html")
	args := []string{"map", "-C", dir, "-base", "main", "-no-route", "-out", target}
	var out, errw bytes.Buffer
	if code := run(args, &out, &errw); code != 0 || strings.Contains(errw.String(), "saved result") {
		t.Fatalf("first run: exit %d %q", code, errw.String())
	}
	first, _ := os.ReadFile(target)
	if !strings.Contains(string(first), `"beforeKnown":true`) {
		t.Errorf("the base commit was not scanned: %q", errw.String())
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".diffora", "cache", "*.json")); len(m) != 1 {
		t.Fatalf("cache files = %v", m)
	}
	// Second run: no scan. A parser that fails proves it is not used.
	parsers.New = func() lang.Parser { t.Error("the second run must not scan"); return fakeTS{} }
	errw.Reset()
	if code := run(args, &out, &errw); code != 0 || !strings.Contains(errw.String(), "saved result") || !strings.Contains(errw.String(), "diffora: stage: reading\n") {
		t.Fatalf("second run: exit %d %q", code, errw.String())
	}
	second, _ := os.ReadFile(target)
	if !strings.Contains(string(second), `"beforeKnown":true`) {
		t.Error("the saved result lost the Before data")
	}
	// -rescan scans again.
	scans := 0
	parsers.New = func() lang.Parser { scans++; return fakeTS{} }
	errw.Reset()
	if code := run(append(args, "-rescan"), &out, &errw); code != 0 || scans == 0 || strings.Contains(errw.String(), "saved result") {
		t.Fatalf("rescan: exit %d scans=%d %q", code, scans, errw.String())
	}
}

func pageReport(t *testing.T, path string) match.Report {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := page.Read(b)
	if err != nil {
		t.Fatalf("no report in %s: %v", path, err)
	}
	return rep
}

func TestMapFindsConflictsWithTheBaseTip(t *testing.T) {
	old := parsers.New
	parsers.New = func() lang.Parser { return fakeTS{} }
	defer func() { parsers.New = old }()

	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "src/payments/refund.ts", "a\nb\nc\n")
	write(t, dir, "src/ledger/book.ts", "keep\n")
	write(t, dir, ".diffora/notes.txt", "n\n")
	write(t, dir, ".diffora/stations.yaml", `stations:
  - {id: payments, name: Payments, files: ["src/payments/**"]}
  - {id: ledger, name: Ledger, files: ["src/ledger/**"]}
edges:
  - {from: payments, to: ledger}
hide: [".diffora/**"]
`)
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "tag", "start")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	write(t, dir, "src/payments/refund.ts", "a\nPR\nc\n")
	write(t, dir, "src/ledger/book.ts", "pr\n")
	write(t, dir, ".diffora/notes.txt", "pr\n")
	gitIn(t, dir, "commit", "-q", "-am", "pr")
	gitIn(t, dir, "checkout", "-q", "main")
	write(t, dir, "src/payments/refund.ts", "a\nMAIN\nc\n")
	write(t, dir, ".diffora/notes.txt", "main\n")
	gitIn(t, dir, "rm", "-q", "src/ledger/book.ts")
	gitIn(t, dir, "commit", "-q", "-am", "main moves on")
	gitIn(t, dir, "checkout", "-q", "pr")
	mainTip, _ := repo.Git(dir, "rev-parse", "main")

	target := filepath.Join(t.TempDir(), "pr.html")
	args := []string{"map", "-C", dir, "-base", "main", "-no-route", "-out", target}
	mapRun := func(t *testing.T, args []string) string {
		t.Helper()
		var out, errw bytes.Buffer
		if code := run(args, &out, &errw); code != 0 {
			t.Fatalf("exit %d %q", code, errw.String())
		}
		return errw.String()
	}

	t.Run("a check that could not run is not saved", func(t *testing.T) {
		// A git that fails merge-tree, as git before 2.38 does.
		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		bin := t.TempDir()
		write(t, bin, "git", "#!/bin/sh\nfor a; do [ \"$a\" = merge-tree ] && exit 129; done\nexec "+realGit+" \"$@\"\n")
		os.Chmod(filepath.Join(bin, "git"), 0o755)
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		if errs := mapRun(t, args); !strings.Contains(errs, "could not check for conflicts") {
			t.Errorf("no note: %q", errs)
		}
		if c := pageReport(t, target).Conflicts; c == nil || c.Checked {
			t.Errorf("conflicts = %+v, want a check that did not run", c)
		}
	})

	want := &repo.Conflicts{Tip: strings.TrimSpace(string(mainTip)), Checked: true, Files: []repo.ConflictFile{
		{Path: ".diffora/notes.txt", Kind: "contents", Hunks: []repo.ConflictHunk{{Ours: []string{"pr"}, Theirs: []string{"main"}}}},
		{Path: "src/ledger/book.ts", Kind: "modify/delete"},
		{Path: "src/payments/refund.ts", Kind: "contents", Hunks: []repo.ConflictHunk{{Ours: []string{"PR"}, Theirs: []string{"MAIN"}}}},
	}}
	for _, run1 := range []string{"first", "saved"} {
		t.Run(run1+" run finds them against the base tip", func(t *testing.T) {
			errs := mapRun(t, args)
			if saved := strings.Contains(errs, "saved result"); saved != (run1 == "saved") {
				t.Fatalf("used the saved result = %v: %q", saved, errs)
			}
			got := pageReport(t, target).Conflicts
			if gb, _ := json.Marshal(got); string(gb) != mustJSON(t, want) {
				t.Errorf("conflicts = %s\nwant %s", gb, mustJSON(t, want))
			}
		})
	}

	t.Run("against the commit the PR branched from it merges cleanly", func(t *testing.T) {
		mapRun(t, []string{"map", "-C", dir, "-base", "start", "-no-route", "-out", target})
		if c := pageReport(t, target).Conflicts; c == nil || !c.Checked || len(c.Files) != 0 {
			t.Errorf("clean PR: conflicts = %+v", c)
		}
	})
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestNoStoriesIsGoneNoRouteReplacesIt(t *testing.T) {
	old := "-no-" + "stories"
	for _, cmd := range []string{"map", "view", "serve"} {
		var out, errw bytes.Buffer
		if code := run([]string{cmd, old}, &out, &errw); code != 2 || !strings.Contains(errw.String(), "flag provided but not defined: "+old) {
			t.Errorf("%s %s: exit %d %q", cmd, old, code, errw.String())
		}
		errw.Reset()
		run([]string{cmd, "-no-route", "-h"}, &out, &errw)
		if strings.Contains(errw.String(), "not defined: -no-route") {
			t.Errorf("%s does not take -no-route: %q", cmd, errw.String())
		}
	}
}

func TestViewAndServeHelpExplainModelAndTracing(t *testing.T) {
	for _, cmd := range []string{"map", "view", "serve"} {
		var out, errw bytes.Buffer
		if code := run([]string{cmd, "-h"}, &out, &errw); code != 2 {
			t.Errorf("%s -h: exit %d", cmd, code)
		}
		for _, want := range []string{
			"model for the api backend (default " + llm.DefaultModel + ") or the openai backend (no default)",
			"match files to stations only; do not follow changed lines to the lines they cross",
		} {
			if !strings.Contains(errw.String(), want) {
				t.Errorf("%s -h: missing %q in %q", cmd, want, errw.String())
			}
		}
	}
}
