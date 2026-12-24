package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess"
)

func TestViewFetchesThePRAndBuildsItsPage(t *testing.T) {
	origin := t.TempDir()
	gitIn(t, origin, "init", "-q", "--bare", "-b", "main")
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "remote", "add", "origin", origin)
	write(t, dir, "src/payments/refund.py", "x")
	write(t, dir, ".diffora/stations.yaml", stationFile+"hide: [\".diffora/**\"]\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "push", "-q", "origin", "main")
	gitIn(t, dir, "checkout", "-q", "-b", "refund-flow")
	write(t, dir, "src/payments/refund.py", "changed")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "pr")
	// GitHub keeps every PR's head at refs/pull/<n>/head on the base repo.
	gitIn(t, dir, "push", "-q", "origin", "HEAD:refs/pull/7/head")
	// The user is on another branch: view must not touch it.
	gitIn(t, dir, "checkout", "-q", "main")

	old := gitaccess.GHRun
	var asked []string
	gitaccess.GHRun = func(d string, args ...string) ([]byte, error) {
		if args[1] == "list" {
			return []byte(`[]`), nil
		}
		asked = args
		return []byte(`{"number":7,"title":"Add refunds","url":"https://github.com/o/r/pull/7","baseRefName":"main","headRefName":"refund-flow"}`), nil
	}
	defer func() { gitaccess.GHRun = old }()

	target := filepath.Join(t.TempDir(), "pr.html")
	var out, errw bytes.Buffer
	if code := run([]string{"view", "https://github.com/o/r/pull/7", "-C", dir, "-no-stories", "-out", target}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if len(asked) < 3 || asked[0] != "pr" || asked[2] != "https://github.com/o/r/pull/7" {
		t.Errorf("gh asked %v", asked)
	}
	b, _ := os.ReadFile(target)
	sha := strings.TrimSpace(gitOut(t, dir, "rev-parse", "refund-flow"))
	for _, want := range []string{`"pr":{"number":7,"title":"Add refunds"`, `"base":"main"`, `"head":"refund-flow"`, `"sha":"` + sha + `"`, "src/payments/refund.py"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("page lacks %s", want)
		}
	}
	if cur := strings.TrimSpace(gitOut(t, dir, "rev-parse", "--abbrev-ref", "HEAD")); cur != "main" {
		t.Errorf("view moved the checkout to %s", cur)
	}
	// Number only, and a PR gh cannot find.
	errw.Reset()
	if code := run([]string{"view", "7", "-C", dir, "-no-stories", "-out", target}, &out, &errw); code != 0 {
		t.Errorf("number only: exit %d %s", code, errw.String())
	}
	gitaccess.GHRun = func(string, ...string) ([]byte, error) { return nil, os.ErrNotExist }
	errw.Reset()
	if code := run([]string{"view", "99", "-C", dir, "-out", target}, &out, &errw); code != 2 || errw.Len() == 0 {
		t.Errorf("a PR gh cannot find must fail: exit %d %q", code, errw.String())
	}
	if code := run([]string{"view"}, &out, &errw); code != 2 {
		t.Errorf("no PR: exit %d", code)
	}
}

// A repo that never ran init: view drafts the station file itself, then maps the PR.
func TestViewRunsInitWhenThereIsNoStationFile(t *testing.T) {
	origin := t.TempDir()
	gitIn(t, origin, "init", "-q", "--bare", "-b", "main")
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "remote", "add", "origin", origin)
	write(t, dir, "src/payments/refund.py", "x")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "push", "-q", "origin", "main")
	gitIn(t, dir, "checkout", "-q", "-b", "refund-flow")
	write(t, dir, "src/payments/refund.py", "changed")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "pr")
	gitIn(t, dir, "push", "-q", "origin", "HEAD:refs/pull/7/head")

	old := gitaccess.GHRun
	gitaccess.GHRun = func(string, ...string) ([]byte, error) {
		return []byte(`{"number":7,"title":"Add refunds","url":"https://github.com/o/r/pull/7","baseRefName":"main","headRefName":"refund-flow"}`), nil
	}
	defer func() { gitaccess.GHRun = old }()

	bin := fakeClaude(t, stationFile+"hide: [\".diffora/**\"]\n")
	target := filepath.Join(t.TempDir(), "pr.html")
	var out, errw bytes.Buffer
	args := []string{"view", "7", "-C", dir, "-no-stories", "-out", target, "-backend", "claude", "-claude-bin", bin}
	if code := run(args, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".diffora", "stations.yaml")); err != nil {
		t.Errorf("view did not create the station file: %v", err)
	}
	if !strings.Contains(errw.String(), "running `diffora init`") || !strings.Contains(errw.String(), "building the map") {
		t.Errorf("view did not say what it ran:\n%s", errw.String())
	}
	if b, _ := os.ReadFile(target); !strings.Contains(string(b), "src/payments/refund.py") {
		t.Error("page lacks the changed file")
	}

	// With the station file in place, init is not run again.
	errw.Reset()
	if code := run(args, &out, &errw); code != 0 || strings.Contains(errw.String(), "running `diffora init`") {
		t.Errorf("second run: exit %d, stderr:\n%s", code, errw.String())
	}

	// If init cannot produce a station file, view stops with a clear message.
	if err := os.Remove(filepath.Join(dir, ".diffora", "stations.yaml")); err != nil {
		t.Fatal(err)
	}
	errw.Reset()
	bad := append(append([]string{}, args[:len(args)-1]...), filepath.Join(t.TempDir(), "no-such-claude"))
	if code := run(bad, &out, &errw); code != 2 || errw.Len() == 0 {
		t.Errorf("failed init must stop view: exit %d %q", code, errw.String())
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

func TestReadStackWalksTheBranchChain(t *testing.T) {
	old := gitaccess.GHRun
	defer func() { gitaccess.GHRun = old }()
	gitaccess.GHRun = func(string, ...string) ([]byte, error) {
		return []byte(`[
{"number":437,"title":"Data model","state":"MERGED","baseRefName":"main","headRefName":"refund-model"},
{"number":438,"title":"Flow","state":"OPEN","baseRefName":"refund-model","headRefName":"refund-flow"},
{"number":439,"title":"Admin UI","state":"OPEN","baseRefName":"refund-flow","headRefName":"refund-ui"},
{"number":12,"title":"Unrelated","state":"OPEN","baseRefName":"main","headRefName":"other"}]`), nil
	}
	got, trunk := readStack(".", 438, "Flow", "refund-model", "refund-flow")
	if trunk != "main" || len(got) != 3 || got[0].Number != 437 || got[0].State != "merged" || !got[1].Current || got[1].Title != "Flow" || got[2].Number != 439 {
		t.Errorf("stack = %+v, trunk %q", got, trunk)
	}
	if s, _ := readStack(".", 12, "Unrelated", "main", "other"); s != nil {
		t.Errorf("a PR on its own has no stack, got %+v", s)
	}
}

func TestViewRefusesEditWithStationsRev(t *testing.T) {
	old := gitaccess.GHRun
	gitaccess.GHRun = func(string, ...string) ([]byte, error) {
		t.Fatal("gh was called")
		return nil, nil
	}
	defer func() { gitaccess.GHRun = old }()
	var out, errw bytes.Buffer
	if code := run([]string{"view", "7", "-edit", "-stations-rev", "abc123"}, &out, &errw); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	if !strings.Contains(errw.String(), "-edit cannot be used with -stations-rev") {
		t.Errorf("message: %q", errw.String())
	}
}
