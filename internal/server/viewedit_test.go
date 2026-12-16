package server

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
	"github.com/Diffora-dev/diffora/internal/stationfile"
)

const localStations = `stations:
  # the app
  - {id: app, name: App, group: Web, files: ["src/**"]}
  - {id: stripe, name: Stripe, group: External}

edges:
  - {from: app, to: stripe}
`

// A clone with a PR head in refs/diffora/pr/7/head and a station file git does not track.
func localEditRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for p, body := range map[string]string{"src/a.py": "x = 1\n", "scripts/backfill.py": "print(1)\n"} {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), []byte(body), 0o644)
	}
	for _, args := range [][]string{
		{"init", "-q"}, {"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "x"},
		{"update-ref", "refs/diffora/pr/7/head", "HEAD"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.MkdirAll(filepath.Join(dir, ".diffora"), 0o755)
	os.WriteFile(filepath.Join(dir, ".diffora", "stations.yaml"), []byte(localStations), 0o644)
	return dir
}

func newLocalEdit(t *testing.T, dir string, rebuild func() error) (*localEdit, *httptest.Server) {
	t.Helper()
	page := filepath.Join(t.TempDir(), "pr.html")
	os.WriteFile(page, []byte(`<html>page</html>`), 0o644)
	l := &localEdit{dir: dir, file: stationfile.DefaultFile, head: "refs/diffora/pr/7/head", page: page, ref: prurl.Ref{Owner: "o", Repo: "r", Number: 7}, rebuild: rebuild}
	ts := httptest.NewServer(l.handler())
	t.Cleanup(ts.Close)
	return l, ts
}

func post(t *testing.T, ts *httptest.Server, path, body, origin string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return res.StatusCode, m
}

const claimScripts = `{"ops": {"claim": [{"paths": ["scripts/**"], "to": "app"}]}}`

func TestLocalEditGivesUnownedFilesToAStationOnDiskOnly(t *testing.T) {
	dir := localEditRepo(t)
	builds := 0
	_, ts := newLocalEdit(t, dir, func() error { builds++; return nil })
	file := filepath.Join(dir, ".diffora", "stations.yaml")

	// the page is served at the PR's own path, which is what makes it editable
	if res, err := http.Get(ts.URL + "/o/r/pull/7"); err != nil || res.StatusCode != 200 {
		t.Fatalf("page: %v %v", err, res)
	}

	// a dry run shows the change and writes nothing
	code, m := post(t, ts, "/api/edit/stations/o/r/7?dry=1", claimScripts, ts.URL)
	if code != 200 || m["tracked"] != false {
		t.Fatalf("dry run: %d %v", code, m)
	}
	diff, _ := json.Marshal(m["diff"])
	if !strings.Contains(string(diff), `{"op":"+","text":"  - {id: app, name: App, group: Web, files: [\"src/**\", \"scripts/**\"]}"}`) {
		t.Errorf("the preview should show the new files list: %s", diff)
	}
	if b, _ := os.ReadFile(file); string(b) != localStations || builds != 0 {
		t.Fatalf("a dry run must not write or rebuild (builds %d):\n%s", builds, b)
	}

	// saving writes the file in place, rebuilds the page, and offers undo; git is not touched
	code, m = post(t, ts, "/api/edit/stations/o/r/7", claimScripts, ts.URL)
	if code != 200 || m["undo"] != true || builds != 1 {
		t.Fatalf("save: %d %v (builds %d)", code, m, builds)
	}
	b, _ := os.ReadFile(file)
	if !strings.Contains(string(b), `files: ["src/**", "scripts/**"]`) || !strings.Contains(string(b), "# the app") {
		t.Errorf("the claim was not written in place:\n%s", b)
	}
	if st := gitOut(t, dir, "status", "--porcelain", "--untracked-files=all", "--", "src", "scripts"); st != "" {
		t.Errorf("nothing in the repo besides the station file should change: %q", st)
	}

	// undo puts the file back as it was
	code, m = post(t, ts, "/api/edit/undo/o/r/7", `{}`, ts.URL)
	if code != 200 || m["undo"] == true || builds != 2 {
		t.Fatalf("undo: %d %v (builds %d)", code, m, builds)
	}
	if b, _ := os.ReadFile(file); string(b) != localStations {
		t.Errorf("undo did not restore the file:\n%s", b)
	}
	if code, _ := post(t, ts, "/api/edit/undo/o/r/7", `{}`, ts.URL); code != http.StatusUnprocessableEntity {
		t.Errorf("a second undo has nothing to undo: %d", code)
	}
}

func TestLocalEditSaysWhatItCanDo(t *testing.T) {
	_, ts := newLocalEdit(t, localEditRepo(t), func() error { return nil })
	res, err := http.Get(ts.URL + "/api/capabilities")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var c map[string]any
	if err := json.NewDecoder(res.Body).Decode(&c); err != nil {
		t.Fatal(err)
	}
	// it can edit, assign and undo; it has no /api/file or /api/graph, so the page must not ask for them
	if c["edit"] != true || c["assign"] != true || c["undo"] != true || c["files"] != false || c["graph"] != false {
		t.Errorf("capabilities: %v", c)
	}
}

func TestLocalEditRefusesWhatItShouldNot(t *testing.T) {
	dir := localEditRepo(t)
	_, ts := newLocalEdit(t, dir, func() error { return nil })
	if code, _ := post(t, ts, "/api/edit/stations/o/r/7", claimScripts, "https://evil.example"); code != http.StatusBadRequest {
		t.Errorf("another site cannot edit: %d", code)
	}
	if code, _ := post(t, ts, "/api/edit/stations/o/r/8", claimScripts, ts.URL); code != http.StatusBadRequest {
		t.Errorf("only this PR can be edited: %d", code)
	}
	if code, m := post(t, ts, "/api/edit/stations/o/r/7", `{"ops": {"claim": [{"paths": ["x"], "to": "stripe"}]}}`, ts.URL); code != http.StatusUnprocessableEntity || !strings.Contains(m["error"].(string), "outside the repo") {
		t.Errorf("an outside station cannot own files: %d %v", code, m)
	}
}

func TestLocalEditTakesTheChangeBackWhenThePageCannotBeBuilt(t *testing.T) {
	dir := localEditRepo(t)
	fail := true
	_, ts := newLocalEdit(t, dir, func() error {
		if fail {
			fail = false
			return errors.New("boom")
		}
		return nil
	})
	code, m := post(t, ts, "/api/edit/stations/o/r/7", claimScripts, ts.URL)
	if code != http.StatusUnprocessableEntity || !strings.Contains(m["error"].(string), "taken back") {
		t.Fatalf("want the change taken back: %d %v", code, m)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".diffora", "stations.yaml")); string(b) != localStations {
		t.Errorf("the old file should be back:\n%s", b)
	}
}

func TestServeLocalEditOpensTheBrowserOnlyWhenAsked(t *testing.T) {
	oldOpen, oldServe := openURL, serve
	t.Cleanup(func() { openURL, serve = oldOpen, oldServe })
	var served string
	serve = func(ln net.Listener, _ http.Handler) error {
		served = "http://" + ln.Addr().String() + "/o/r/pull/7"
		return ln.Close()
	}
	ref := prurl.Ref{Owner: "o", Repo: "r", Number: 7}
	for _, open := range []bool{false, true} {
		var opened []string
		openURL = func(u string) error { opened = append(opened, u); return nil }
		var errw strings.Builder
		if code := ServeLocalEdit(localEditRepo(t), stationfile.DefaultFile, "refs/diffora/pr/7/head", "pr.html", ref, nil, open, &errw); code != 0 {
			t.Fatalf("open=%v: exit %d %s", open, code, errw.String())
		}
		if !strings.Contains(errw.String(), served) {
			t.Errorf("open=%v: address %s not printed: %s", open, served, errw.String())
		}
		want := 0
		if open {
			want = 1
		}
		if len(opened) != want || (want == 1 && opened[0] != served) {
			t.Errorf("open=%v: opener called with %v, want %d call(s) with %s", open, opened, want, served)
		}
	}
}
