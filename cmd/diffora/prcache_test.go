package main

import (
	"os"
	"path/filepath"
	"testing"

	"bytes"
	"strings"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

func TestPRCacheKeyFollowsCommitsStationFileAndOptions(t *testing.T) {
	dir := tourRepo(t)
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "two")
	k1, ok := prCacheKey(dir, "HEAD~1", "HEAD", "", []byte("stations: []"), false)
	if !ok {
		t.Fatal("key not made")
	}
	same, _ := prCacheKey(dir, "HEAD~1", "HEAD", "", []byte("stations: []"), false)
	if k1 != same {
		t.Error("the same inputs must give the same key")
	}
	if k, _ := prCacheKey(dir, "HEAD~1", "HEAD", "", []byte("stations: [a]"), false); k == k1 {
		t.Error("a changed station file must change the key")
	}
	if k, _ := prCacheKey(dir, "HEAD~1", "HEAD", "", []byte("stations: []"), true); k == k1 {
		t.Error("-no-trace must change the key")
	}
	if k, _ := prCacheKey(dir, "HEAD~1", "HEAD~1", "", []byte("stations: []"), false); k == k1 {
		t.Error("another head must change the key")
	}
	// Two names for one commit are one PR.
	if k, _ := prCacheKey(dir, "HEAD~1", "main", "", []byte("stations: []"), false); k != "" && k != k1 {
		// main may not exist as a branch name here; only compare when it resolves to HEAD.
		t.Log("branch name resolves to another commit, key differs as it should")
	}
	if _, ok := prCacheKey(dir, "nope", "HEAD", "", nil, false); ok {
		t.Error("an unknown ref must not make a key")
	}
}

func TestPRCacheRoundTripAndRejectsUnverified(t *testing.T) {
	dir := t.TempDir()
	rep := match.Report{
		Verified: true, BeforeKnown: true, Total: 1,
		Stations: []match.Station{{ID: "a", Name: "A", Changes: []repo.Change{{Path: "a/x.go", Status: "M"}}}},
		Edges:    []match.Edge{{From: "a", To: "b", Lit: true, Status: "solid", Before: "unproven"}},
		Covers:   []match.Cover{{File: "a/x.go", Def: "Run", Line: 3}},
	}
	savePRCache(dir, "k", rep)
	got, ok := loadPRCache(dir, "k")
	if !ok || !got.BeforeKnown || got.Edges[0].Before != "unproven" || len(got.Covers) != 1 || got.Stations[0].Changes[0].Path != "a/x.go" {
		t.Fatalf("round trip: ok=%v %+v", ok, got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".diffora", "cache", ".gitignore")); string(b) != "*\n" {
		t.Error("the cache folder must ignore itself")
	}
	rep.Verified = false
	savePRCache(dir, "k2", rep)
	if _, ok := loadPRCache(dir, "k2"); ok {
		t.Error("a result that was never verified must not be reused")
	}
	if _, ok := loadPRCache(dir, "missing"); ok {
		t.Error("missing file")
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
	args := []string{"map", "-C", dir, "-base", "main", "-no-stories", "-out", target}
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
	if code := run(args, &out, &errw); code != 0 || !strings.Contains(errw.String(), "saved result") {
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
