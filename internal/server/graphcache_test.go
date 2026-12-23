package server

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/prcheck/filegraph"
)

func gitIn(t *testing.T, s *server, args ...string) {
	t.Helper()
	full := append([]string{"-C", filepath.Join(s.cache, "repos", "o", "r"), "-c", "user.name=t", "-c", "user.email=t@t"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func openPage(s *server, number int) {
	page := s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: number})
	os.MkdirAll(filepath.Dir(page), 0o755)
	os.WriteFile(page, []byte("<html></html>"), 0o644)
}

func readyGraph(t *testing.T, url string) string {
	t.Helper()
	var body string
	waitFor(t, "the graph at "+url, func() bool {
		var code int
		code, body = get(t, url)
		return code == 200
	})
	return body
}

func TestFileGraphFollowsTheNewHeadAfterRefresh(t *testing.T) {
	if parsers.New == nil {
		t.Skip("built without a code parser")
	}
	s, ts := newTestServer(t)
	fileTestRepo(t, s)
	openPage(s, 5)
	url := ts.URL + "/api/graph/o/r/5?path=pkg/a.py"
	if body := readyGraph(t, url); strings.Contains(body, "pkg/b.py") {
		t.Fatalf("before the head moved: %s", body)
	}
	s.build = func(_ prurl.Ref, out string, _ func(string)) error {
		os.WriteFile(filepath.Join(s.cache, "repos", "o", "r", "pkg", "b.py"), []byte("from pkg.a import a\n\ndef b():\n    return a()\n"), 0o644)
		gitIn(t, s, "add", "pkg/b.py")
		gitIn(t, s, "commit", "-q", "-m", "b")
		gitIn(t, s, "update-ref", "refs/diffora/pr/5/head", "HEAD")
		return os.WriteFile(out, []byte("<html></html>"), 0o644)
	}
	get(t, ts.URL+"/o/r/pull/5?refresh=1")
	get(t, ts.URL+"/o/r/pull/5") // refresh redirects here; this visit starts the rebuild
	waitFor(t, "the rebuilt page", func() bool {
		_, body := get(t, ts.URL+"/api/status/o/r/5")
		return strings.Contains(body, "done")
	})
	if body := readyGraph(t, url); !strings.Contains(body, `"path":"pkg/b.py"`) {
		t.Fatalf("after the head moved: %s", body)
	}
}

func TestFileGraphCacheKeepsAtMostFourHeads(t *testing.T) {
	s, ts := newTestServer(t)
	fileTestRepo(t, s)
	for n := 1; n <= 5; n++ {
		gitIn(t, s, "commit", "-q", "--allow-empty", "-m", fmt.Sprint(n))
		gitIn(t, s, "update-ref", fmt.Sprintf("refs/diffora/pr/%d/head", n), "HEAD")
		openPage(s, n)
	}
	s.graph = func(prurl.Ref, string) (*filegraph.Whole, error) { return wholeOf(t), nil }
	url := func(n int) string { return fmt.Sprintf("%s/api/graph/o/r/%d?path=src/b.ts", ts.URL, n) }

	for _, n := range []int{1, 2, 3, 4} {
		readyGraph(t, url(n))
	}
	readyGraph(t, url(1))
	readyGraph(t, url(5))
	for _, n := range []int{1, 3, 4, 5} {
		if code, body := get(t, url(n)); code != 200 {
			t.Errorf("head %d should still be kept: %d %s", n, code, body)
		}
	}
	if code, body := get(t, url(2)); code != 202 {
		t.Errorf("head 2 was asked about least recently and should be gone: %d %s", code, body)
	}
	readyGraph(t, url(2))
}
