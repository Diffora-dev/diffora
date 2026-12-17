package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
)

func stationEditRepo(t *testing.T, s *server) string {
	t.Helper()
	fileTestRepo(t, s)
	file := filepath.Join(s.cache, "repos", "o", "r", ".diffora", "stations.yaml")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("stations:\n  - {id: a, name: A, group: G, files: [\"pkg/**\"]}\n  - {id: b, name: B, group: G, files: [\"logo.bin\"]}\n\nedges:\n  - {from: a, to: b}\n"), 0o644)
	writeEditPage(t, s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 5}))
	return file
}

func postRename(url, origin, id, name string) <-chan string {
	done := make(chan string, 1)
	go func() {
		req, _ := http.NewRequest("POST", url, strings.NewReader(`{"ops":{"rename":[{"id":"`+id+`","name":"`+name+`"}]}}`))
		req.Header.Set("Origin", origin)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- err.Error()
			return
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		done <- r.Status + " " + string(b)
	}()
	return done
}

func TestTwoStationEditsAtOnceBothLand(t *testing.T) {
	s, ts := newTestServer(t)
	file := stationEditRepo(t, s)
	url := ts.URL + "/api/edit/stations/o/r/5"

	mu := s.repoLock(prurl.Ref{Owner: "o", Repo: "r", Number: 5})
	mu.Lock()
	first, second := postRename(url, ts.URL, "a", "Alpha"), postRename(url, ts.URL, "b", "Beta")
	time.Sleep(200 * time.Millisecond)
	mu.Unlock()

	for _, got := range []string{<-first, <-second} {
		if !strings.HasPrefix(got, "200") {
			t.Errorf("edit: %s", got)
		}
	}
	got, _ := os.ReadFile(file)
	for _, want := range []string{"Alpha", "Beta"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("station file lost %q:\n%s", want, got)
		}
	}
}

func TestStationEditWaitsForTheBuild(t *testing.T) {
	s, ts := newTestServer(t)
	file := stationEditRepo(t, s)
	before, _ := os.ReadFile(file)
	building, release := make(chan struct{}), make(chan struct{})
	s.build = serveBuild(func(args []string, _, _ io.Writer) int {
		close(building)
		<-release
		os.WriteFile(args[4], []byte("<html></html>"), 0o644)
		return 0
	}, s.cache, nil, s.repoLock, s.log)
	get(t, ts.URL+"/o/r/pull/6")
	<-building

	done := postRename(ts.URL+"/api/edit/stations/o/r/5", ts.URL, "a", "Alpha")
	time.Sleep(200 * time.Millisecond)
	if during, _ := os.ReadFile(file); string(during) != string(before) {
		t.Errorf("the station file changed during the build:\n%s", during)
	}
	close(release)
	if got := <-done; !strings.HasPrefix(got, "200") {
		t.Fatalf("edit after the build: %s", got)
	}
	if after, _ := os.ReadFile(file); !strings.Contains(string(after), "Alpha") {
		t.Errorf("the edit was not saved:\n%s", after)
	}
	waitFor(t, "the build to finish", func() bool {
		_, body := get(t, ts.URL+"/api/status/o/r/6")
		return strings.Contains(body, "done")
	})
}
