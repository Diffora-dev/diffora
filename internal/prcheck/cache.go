package prcheck

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

// prCacheVersion changes when a scan or trace result would come out differently
// for the same inputs, so older saved results are not used.
// 2: Python, Java and Go files are read too, so a saved result from before has no calls for them.
// 3: a cover says where its function begins and ends, so the page can colour all of its lines.
// 4: the result holds the PR's conflicts with the base tip.
const prCacheVersion = "4"

const prCacheDir = ".diffora/cache"

// CacheKey names the saved result for one PR: the two commits, the station
// file that was used and the options that change the answer. ok is false when a
// commit cannot be resolved, which means nothing is saved or loaded.
func CacheKey(dir, base, head, stationsRev string, stationFile []byte, noTrace bool) (string, bool) {
	rev := func(r string) (string, bool) {
		out, err := repo.Git(dir, "rev-parse", "--verify", r+"^{commit}")
		return strings.TrimSpace(string(out)), err == nil
	}
	b, ok1 := rev(base)
	h, ok2 := rev(head)
	if !ok1 || !ok2 {
		return "", false
	}
	s := h
	if stationsRev != "" {
		var ok bool
		if s, ok = rev(stationsRev); !ok {
			return "", false
		}
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\n%s\n%s\n%s\n%v\n", prCacheVersion, b, h, s, noTrace)))
	fsum := sha256.Sum256(stationFile)
	return hex.EncodeToString(sum[:8]) + "-" + hex.EncodeToString(fsum[:4]), true
}

func prCachePath(dir, key string) string { return filepath.Join(dir, prCacheDir, key+".json") }

// LoadCache returns the result saved under key in dir. The bool is false when
// there is none or it was never verified.
func LoadCache(dir, key string) (match.Report, bool) {
	var rep match.Report
	data, err := os.ReadFile(prCachePath(dir, key))
	if err != nil || json.Unmarshal(data, &rep) != nil || !rep.Verified {
		return match.Report{}, false
	}
	return rep, true
}

// SaveCache saves rep under key in dir. A failed write is ignored: the result
// is rebuilt next time.
func SaveCache(dir, key string, rep match.Report) {
	p := prCachePath(dir, key)
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(filepath.Dir(p), ".gitignore"), []byte("*\n"), 0o644) // derived data, not for git
	if data, err := json.Marshal(rep); err == nil {
		_ = os.WriteFile(p, data, 0o644)
	}
}
