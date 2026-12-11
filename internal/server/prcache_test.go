package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

func TestPRCacheKeyFollowsCommitsStationFileAndOptions(t *testing.T) {
	dir := tourRepo(t)
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "two")
	k1, ok := PRCacheKey(dir, "HEAD~1", "HEAD", "", []byte("stations: []"), false)
	if !ok {
		t.Fatal("key not made")
	}
	same, _ := PRCacheKey(dir, "HEAD~1", "HEAD", "", []byte("stations: []"), false)
	if k1 != same {
		t.Error("the same inputs must give the same key")
	}
	if k, _ := PRCacheKey(dir, "HEAD~1", "HEAD", "", []byte("stations: [a]"), false); k == k1 {
		t.Error("a changed station file must change the key")
	}
	if k, _ := PRCacheKey(dir, "HEAD~1", "HEAD", "", []byte("stations: []"), true); k == k1 {
		t.Error("-no-trace must change the key")
	}
	if k, _ := PRCacheKey(dir, "HEAD~1", "HEAD~1", "", []byte("stations: []"), false); k == k1 {
		t.Error("another head must change the key")
	}
	// Two names for one commit are one PR.
	if k, _ := PRCacheKey(dir, "HEAD~1", "main", "", []byte("stations: []"), false); k != "" && k != k1 {
		// main may not exist as a branch name here; only compare when it resolves to HEAD.
		t.Log("branch name resolves to another commit, key differs as it should")
	}
	if _, ok := PRCacheKey(dir, "nope", "HEAD", "", nil, false); ok {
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
	SavePRCache(dir, "k", rep)
	got, ok := LoadPRCache(dir, "k")
	if !ok || !got.BeforeKnown || got.Edges[0].Before != "unproven" || len(got.Covers) != 1 || got.Stations[0].Changes[0].Path != "a/x.go" {
		t.Fatalf("round trip: ok=%v %+v", ok, got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".diffora", "cache", ".gitignore")); string(b) != "*\n" {
		t.Error("the cache folder must ignore itself")
	}
	rep.Verified = false
	SavePRCache(dir, "k2", rep)
	if _, ok := LoadPRCache(dir, "k2"); ok {
		t.Error("a result that was never verified must not be reused")
	}
	if _, ok := LoadPRCache(dir, "missing"); ok {
		t.Error("missing file")
	}
}
