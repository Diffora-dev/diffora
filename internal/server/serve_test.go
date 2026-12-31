package server

import (
	"bytes"
	"context"
	"errors"
	"github.com/Diffora-dev/diffora/internal/ai/ask"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/prcheck/filegraph"
)

func newTestServer(t *testing.T) (*server, *httptest.Server) {
	t.Helper()
	s := newServer(t.TempDir())
	s.check = func(prurl.Ref) (bool, error) { return false, nil }
	s.build = func(ref prurl.Ref, out string, step func(string)) error {
		return os.WriteFile(out, []byte("<html>the map for "+ref.Key()+"</html>"), 0o644)
	}
	ts := httptest.NewServer(s.handler())
	t.Cleanup(ts.Close)
	return s, ts
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestHomeIsServed(t *testing.T) {
	_, ts := newTestServer(t)
	code, body := get(t, ts.URL+"/")
	if code != 200 || !strings.Contains(body, "Understand what the PR is shipping") || !strings.Contains(body, `data-mode="home"`) {
		t.Fatalf("home: %d %.200s", code, body)
	}
}

func TestPROpensThenServesTheMap(t *testing.T) {
	s, ts := newTestServer(t)
	release := make(chan struct{})
	s.build = func(ref prurl.Ref, out string, step func(string)) error {
		step("Building the map")
		<-release
		return os.WriteFile(out, []byte("<html>the map</html>"), 0o644)
	}
	code, body := get(t, ts.URL+"/stripe-labs/payments/pull/438")
	if code != 200 || !strings.Contains(body, `data-mode="opening"`) || !strings.Contains(body, `data-poll="/api/status/stripe-labs/payments/438"`) {
		t.Fatalf("opening: %d %.300s", code, body)
	}
	waitFor(t, "step", func() bool {
		_, b := get(t, ts.URL+"/api/status/stripe-labs/payments/438")
		return strings.Contains(b, `"running"`) && strings.Contains(b, "Building the map")
	})
	// A second visit while it runs must not start a second build.
	if code, body := get(t, ts.URL+"/stripe-labs/payments/pull/438"); code != 200 || !strings.Contains(body, `data-mode="opening"`) {
		t.Fatalf("second visit: %d", code)
	}
	close(release)
	waitFor(t, "done", func() bool {
		_, b := get(t, ts.URL+"/api/status/stripe-labs/payments/438")
		return strings.Contains(b, `"done"`)
	})
	if code, body := get(t, ts.URL+"/stripe-labs/payments/pull/438"); code != 200 || body != "<html>the map</html>" {
		t.Fatalf("map: %d %q", code, body)
	}
	// The same page answers GitHub's other tabs for the PR.
	if code, body := get(t, ts.URL+"/stripe-labs/payments/pull/438/files"); code != 200 || !strings.Contains(body, "the map") {
		t.Fatalf("files tab: %d %q", code, body)
	}
}

func TestRefreshDropsTheSavedPageThenGoesToThePlainAddress(t *testing.T) {
	s, ts := newTestServer(t)
	page := s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 5})
	os.MkdirAll(filepath.Dir(page), 0o755)
	os.WriteFile(page, []byte("<html>old map</html>"), 0o644)

	r, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(ts.URL + "/o/r/pull/5?refresh=1")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 302 || r.Header.Get("Location") != "/o/r/pull/5" {
		t.Fatalf("refresh: %d %q, want 302 to /o/r/pull/5", r.StatusCode, r.Header.Get("Location"))
	}
	if _, err := os.Stat(page); !os.IsNotExist(err) {
		t.Fatalf("the old page is still saved: %v", err)
	}
	if code, body := get(t, ts.URL+"/o/r/pull/5"); code != 200 || !strings.Contains(body, `data-mode="opening"`) {
		t.Fatalf("after refresh: %d %.200s", code, body)
	}
}

func TestMissingPublicPRShowsNotFoundOnceThenRetries(t *testing.T) {
	s, ts := newTestServer(t)
	calls := 0
	s.check = func(prurl.Ref) (bool, error) { calls++; return false, errPRNotFound }
	get(t, ts.URL+"/o/r/pull/9")
	waitFor(t, "notfound", func() bool {
		_, b := get(t, ts.URL+"/api/status/o/r/9")
		return strings.Contains(b, `"notfound"`)
	})
	code, body := get(t, ts.URL+"/o/r/pull/9")
	if code != 404 || !strings.Contains(body, `data-mode="notfound"`) {
		t.Fatalf("notfound: %d %.200s", code, body)
	}
	// Shown once; the next visit starts over.
	if code, body := get(t, ts.URL+"/o/r/pull/9"); code != 200 || !strings.Contains(body, `data-mode="opening"`) {
		t.Fatalf("retry: %d %.200s", code, body)
	}
	_ = calls
}

func TestPrivatePRIsNotFoundWithoutTheFlag(t *testing.T) {
	s, ts := newTestServer(t)
	s.check = func(prurl.Ref) (bool, error) { return true, nil }
	get(t, ts.URL+"/o/secret/pull/1")
	waitFor(t, "notfound", func() bool {
		_, b := get(t, ts.URL+"/api/status/o/secret/1")
		return strings.Contains(b, `"notfound"`)
	})
}

func TestPrivatePROpensWithTheFlag(t *testing.T) {
	s, ts := newTestServer(t)
	s.allowPrivate = true
	s.check = func(prurl.Ref) (bool, error) { return true, nil }
	get(t, ts.URL+"/o/secret/pull/1")
	waitFor(t, "done", func() bool {
		_, b := get(t, ts.URL+"/api/status/o/secret/1")
		return strings.Contains(b, `"done"`)
	})
	if code, body := get(t, ts.URL+"/o/secret/pull/1"); code != 200 || !strings.Contains(body, "the map for o/secret#1") {
		t.Fatalf("map: %d %q", code, body)
	}
}

func TestBuildFailureIsReported(t *testing.T) {
	s, ts := newTestServer(t)
	s.build = func(prurl.Ref, string, func(string)) error { return errors.New("no station file could be drafted") }
	get(t, ts.URL+"/o/r/pull/3")
	waitFor(t, "failed", func() bool {
		_, b := get(t, ts.URL+"/api/status/o/r/3")
		return strings.Contains(b, `"failed"`)
	})
	code, body := get(t, ts.URL+"/o/r/pull/3")
	if code != 500 || !strings.Contains(body, `data-mode="failed"`) || !strings.Contains(body, "no station file could be drafted") {
		t.Fatalf("failed: %d %.300s", code, body)
	}
}

func TestMissingLoginNamesTheVariable(t *testing.T) {
	for _, want := range []string{errNoGitHub.Error(), errNoLLM.Error()} {
		s, ts := newTestServer(t)
		s.logins = func() error { return errors.New(want) }
		get(t, ts.URL+"/o/r/pull/4")
		waitFor(t, "failed", func() bool {
			_, b := get(t, ts.URL+"/api/status/o/r/4")
			return strings.Contains(b, `"failed"`)
		})
		if _, body := get(t, ts.URL+"/o/r/pull/4"); !strings.Contains(body, want) {
			t.Fatalf("want %q in %.300s", want, body)
		}
	}
	if !strings.Contains(errNoGitHub.Error(), "GH_TOKEN") || !strings.Contains(errNoLLM.Error(), "ANTHROPIC_API_KEY") || !strings.Contains(errNoLLM.Error(), "CLAUDE_CODE_OAUTH_TOKEN") {
		t.Fatalf("messages must name the variables: %q %q", errNoGitHub, errNoLLM)
	}
}

func TestNoLLMBlocksOnlyPrivateServeThatWritesRoutes(t *testing.T) {
	noLLM := errors.New("no backend")
	for _, c := range []struct {
		private, noRoute bool
		want             error
	}{
		{false, false, nil},
		{false, true, nil},
		{true, true, nil},
		{true, false, noLLM}, // the reason itself, so "needs a model" is not reported as a missing login
	} {
		if got := llmLogin(c.private && !c.noRoute, nil, noLLM, "claude"); got != c.want {
			t.Errorf("private=%v no-route=%v: got %v, want %v", c.private, c.noRoute, got, c.want)
		}
	}
}

func TestNoChangedFilesIsAFailureNotAHang(t *testing.T) {
	s, ts := newTestServer(t)
	s.build = func(prurl.Ref, string, func(string)) error { return nil } // writes nothing, like `map` with no changes
	get(t, ts.URL+"/o/r/pull/4")
	waitFor(t, "failed", func() bool {
		_, b := get(t, ts.URL+"/api/status/o/r/4")
		return strings.Contains(b, `"failed"`)
	})
	_, body := get(t, ts.URL+"/o/r/pull/4")
	if !strings.Contains(body, "no changed files") {
		t.Fatalf("body: %.300s", body)
	}
}

func TestOtherAddressesAndTabs(t *testing.T) {
	_, ts := newTestServer(t)
	if code, body := get(t, ts.URL+"/o/r/issues/12"); code != 404 || !strings.Contains(body, "That is an issue, not a pull request") {
		t.Fatalf("issue: %d %.200s", code, body)
	}
	if code, body := get(t, ts.URL+"/favicon.ico"); code != 404 || !strings.Contains(body, `data-mode="failed"`) {
		t.Fatalf("favicon: %d", code)
	}
	r, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(ts.URL + "/o/r/pull/5/checks")
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != 302 || r.Header.Get("Location") != "/o/r/pull/5" {
		t.Fatalf("checks tab: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
}

func TestPagePathStaysInsideTheCache(t *testing.T) {
	s := newServer("/cache")
	ref, err := prurl.Parse("github.com/Some-Org/Repo.JS/pull/12")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s.pagePath(ref), filepath.Join("/cache", "pages", "some-org", "repo.js", "12.html"); got != want {
		t.Fatalf("pagePath = %q, want %q", got, want)
	}
}

func TestGithubErrorMapping(t *testing.T) {
	if !errors.Is(ghErr(errors.New("gh api: gh: Not Found (HTTP 404)")), errPRNotFound) {
		t.Fatal("404 should be not found")
	}
	if errors.Is(ghErr(errors.New("gh: API rate limit exceeded (HTTP 403)")), errPRNotFound) {
		t.Fatal("rate limit is not a missing PR")
	}
}

func TestLogsRequestsAndTheJobFromStartToFinish(t *testing.T) {
	s, ts := newTestServer(t)
	buf := &lockedBuf{}
	s.log = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	s.build = func(ref prurl.Ref, out string, step func(string)) error {
		step("Building the map")
		return os.WriteFile(out, []byte("<html>map</html>"), 0o644)
	}
	get(t, ts.URL+"/o/r/pull/8")
	waitFor(t, "done", func() bool {
		_, b := get(t, ts.URL+"/api/status/o/r/8")
		return strings.Contains(b, `"done"`)
	})
	waitFor(t, "job done line", func() bool { return strings.Contains(buf.String(), "job done") })
	log := buf.String()
	for _, want := range []string{`msg=request`, `path=/o/r/pull/8`, `status=200`, `msg="job started"`, `pr=o/r#8`, `msg="job step"`, `step="Building the map"`, `msg="job done"`} {
		if !strings.Contains(log, want) {
			t.Errorf("log is missing %q:\n%s", want, log)
		}
	}
	// Status polls are debug level, so they stay out of the info log.
	if strings.Contains(log, "/api/status/") {
		t.Errorf("status polls should not be logged at info level:\n%s", log)
	}
}

func TestLogsWhyAJobFailed(t *testing.T) {
	s, ts := newTestServer(t)
	buf := &lockedBuf{}
	s.log = slog.New(slog.NewTextHandler(buf, nil))
	s.build = func(prurl.Ref, string, func(string)) error {
		return errors.New("init did not produce a usable station file")
	}
	get(t, ts.URL+"/o/r/pull/9")
	waitFor(t, "failed line", func() bool { return strings.Contains(buf.String(), "job failed") })
	if log := buf.String(); !strings.Contains(log, "level=ERROR") || !strings.Contains(log, "usable station file") {
		t.Fatalf("log: %s", log)
	}
}

func TestDailyFileWritesAndReopens(t *testing.T) {
	dir := t.TempDir()
	d, err := newDailyFile(dir, "serve")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.Write([]byte("first\n"))
	d.day = "1999-01-01" // pretend the date changed; the next write opens today's file
	d.Write([]byte("second\n"))
	files, _ := filepath.Glob(filepath.Join(dir, "serve-*.log"))
	if len(files) != 1 {
		t.Fatalf("files: %v", files)
	}
	b, _ := os.ReadFile(files[0])
	if string(b) != "first\nsecond\n" {
		t.Fatalf("content %q", b)
	}
	if fi, _ := os.Stat(files[0]); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

// lockedBuf is a log sink the test can read while the server is still writing.
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A repo on disk shaped like the server's clone: the PR head is in refs/diffora/pr/<n>/head.
func fileTestRepo(t *testing.T, s *server) {
	t.Helper()
	dir := filepath.Join(s.cache, "repos", "o", "r")
	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "pkg", "a.py"), []byte("def a():\n    return 1\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "logo.bin"), []byte{0x89, 0x50, 0, 0x47}, 0o644)
	for _, args := range [][]string{
		{"init", "-q"}, {"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "x"},
		{"update-ref", "refs/diffora/pr/5/head", "HEAD"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func TestAnyFileOfAnOpenedPRIsServed(t *testing.T) {
	s, ts := newTestServer(t)
	fileTestRepo(t, s)
	page := s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 5})
	os.MkdirAll(filepath.Dir(page), 0o755)
	os.WriteFile(page, []byte("<html></html>"), 0o644)

	code, body := get(t, ts.URL+"/api/file/o/r/5?path=pkg/a.py")
	if code != 200 || body != "def a():\n    return 1\n" {
		t.Fatalf("text file: %d %q", code, body)
	}
	for path, want := range map[string]int{
		"pkg/missing.py": 404,
		"logo.bin":       415,
		"../etc/passwd":  400,
		"/etc/passwd":    400,
		"pkg//a.py":      400,
		"":               400,
	} {
		if code, _ := get(t, ts.URL+"/api/file/o/r/5?path="+path); code != want {
			t.Errorf("path %q: got %d, want %d", path, code, want)
		}
	}
	// Only a PR the server has opened: no page, no files.
	if code, _ := get(t, ts.URL+"/api/file/o/r/6?path=pkg/a.py"); code != 404 {
		t.Errorf("a PR that was never opened: got %d, want 404", code)
	}
	if code, _ := get(t, ts.URL+"/api/file/o/r?path=pkg/a.py"); code != 400 {
		t.Errorf("short address: got %d, want 400", code)
	}
}

func TestFileGraphIsBuiltOnFirstAskThenAnsweredFromMemory(t *testing.T) {
	s, ts := newTestServer(t)
	fileTestRepo(t, s)
	page := s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 5})
	os.MkdirAll(filepath.Dir(page), 0o755)
	os.WriteFile(page, []byte("<html></html>"), 0o644)

	release := make(chan struct{})
	var built int
	var mu sync.Mutex
	s.graph = func(prurl.Ref, string) (*filegraph.Whole, error) {
		<-release
		mu.Lock()
		built++
		mu.Unlock()
		return wholeOf(t), nil
	}
	url := ts.URL + "/api/graph/o/r/5?path=src/b.ts"
	if code, body := get(t, url); code != 202 || !strings.Contains(body, "building") {
		t.Fatalf("first ask: %d %s", code, body)
	}
	if code, _ := get(t, url); code != 202 {
		t.Fatalf("still building: %d", code)
	}
	close(release)
	waitFor(t, "the graph", func() bool { code, _ := get(t, url); return code == 200 })
	_, body := get(t, url)
	if !strings.Contains(body, `"state":"ready"`) || !strings.Contains(body, `"path":"src/a.ts"`) || !strings.Contains(body, `"call":true`) {
		t.Fatalf("ready: %s", body)
	}
	if _, other := get(t, ts.URL+"/api/graph/o/r/5?path=src/a.ts"); !strings.Contains(other, `"path":"src/b.ts"`) {
		t.Fatalf("another file from the same graph: %s", other)
	}
	mu.Lock()
	defer mu.Unlock()
	if built != 1 {
		t.Fatalf("built %d times, want once", built)
	}
	if code, _ := get(t, ts.URL+"/api/graph/o/r/6?path=src/b.ts"); code != 404 {
		t.Errorf("a PR that was never opened: %d", code)
	}
	if code, _ := get(t, ts.URL+"/api/graph/o/r/5?path=../x"); code != 400 {
		t.Errorf("bad path: %d", code)
	}
}

func TestFileGraphFailureIsReportedThenRetried(t *testing.T) {
	s, ts := newTestServer(t)
	fileTestRepo(t, s)
	page := s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 5})
	os.MkdirAll(filepath.Dir(page), 0o755)
	os.WriteFile(page, []byte("<html></html>"), 0o644)
	calls := 0
	s.graph = func(prurl.Ref, string) (*filegraph.Whole, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("boom")
		}
		return wholeOf(t), nil
	}
	url := ts.URL + "/api/graph/o/r/5?path=src/b.ts"
	get(t, url)
	waitFor(t, "the failure", func() bool { code, body := get(t, url); return code == 500 && strings.Contains(body, "boom") })
	waitFor(t, "the retry", func() bool { code, _ := get(t, url); return code == 200 })
}

func wholeOf(t *testing.T) *filegraph.Whole {
	t.Helper()
	files := []lang.File{
		{Path: "src/a.ts", Imports: []lang.Import{{Module: "./b", Specs: []lang.Spec{{Imported: "run", Local: "run"}}}}, Calls: []lang.Call{{Callee: "run", Name: "run", Root: "run", Line: 2}}},
		{Path: "src/b.ts", Defs: []lang.Def{{Name: "run", Kind: "function", StartLine: 1, EndLine: 3}}},
	}
	ix := symbols.NewIndex(files, symbols.Workspace{}, nil)
	ix.SetFiles([]string{"src/a.ts", "src/b.ts"})
	return filegraph.BuildWhole(ix)
}

func TestAskAnswersFromThePageReport(t *testing.T) {
	s, ts := newTestServer(t)
	post := func(path, body string) (int, string) {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	const path, q = "/api/ask/o/r/7", `{"messages":[{"role":"user","content":"why?"}]}`
	if code, _ := post(path, q); code != http.StatusNotImplemented {
		t.Fatalf("no LLM: %d", code)
	}
	var asked string
	s.ask = func(_ context.Context, in ask.Input) (string, error) {
		asked = in.Report.PR.Title + "|" + in.Messages[len(in.Messages)-1].Content
		return "because", nil
	}
	if _, body := get(t, ts.URL+"/api/capabilities"); !strings.Contains(body, `"ask":true`) {
		t.Fatalf("capabilities: %s", body)
	}
	if code, _ := post(path, q); code != http.StatusNotFound {
		t.Fatalf("unopened PR: %d", code)
	}
	ref, _ := prurl.Parse("github.com/o/r/pull/7")
	os.MkdirAll(filepath.Dir(s.pagePath(ref)), 0o755)
	os.WriteFile(s.pagePath(ref), []byte(`<script id="diffora-data" type="application/json">{"pr":{"number":7,"title":"T"}}</script>`), 0o644)
	if code, body := post(path, q); code != 200 || !strings.Contains(body, `"reply":"because"`) || asked != "T|why?" {
		t.Fatalf("answer: %d %s %q", code, body, asked)
	}
	if code, _ := post(path, `{"messages":[]}`); code != http.StatusBadRequest {
		t.Fatalf("empty chat: %d", code)
	}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(q))
	req.Header.Set("Origin", "http://evil.example")
	if r, _ := http.DefaultClient.Do(req); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("cross-site: %d", r.StatusCode)
	}
}

func TestDocsAreServed(t *testing.T) {
	_, ts := newTestServer(t)

	if code, _ := get(t, ts.URL+"/docs"); code != http.StatusFound {
		t.Errorf("/docs: %d, want a redirect", code)
	}
	code, body := get(t, ts.URL+"/docs/quickstart")
	if code != 200 || !strings.Contains(body, "<h1 id=\"quickstart\">Quickstart</h1>") {
		t.Errorf("html page: %d %.200s", code, body)
	}
	code, body = get(t, ts.URL+"/docs/quickstart.md")
	if code != 200 || !strings.HasPrefix(body, "# Quickstart") {
		t.Errorf("markdown page: %d %.100s", code, body)
	}
	code, body = get(t, ts.URL+"/llms.txt")
	if code != 200 || !strings.Contains(body, "/docs/agent-guide.md") {
		t.Errorf("llms.txt: %d %.200s", code, body)
	}
	if code, body = get(t, ts.URL+"/llms-full.txt"); code != 200 || !strings.Contains(body, "# CLI reference") {
		t.Errorf("llms-full.txt: %d", code)
	}
	// only listed pages are published, and a docs path never reaches the PR route
	for _, p := range []string{"/docs/station-file-spec", "/docs/nope.md", "/docs/a/b"} {
		if code, _ := get(t, ts.URL+p); code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", p, code)
		}
	}
}
