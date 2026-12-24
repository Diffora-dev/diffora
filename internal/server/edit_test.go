package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
)

func postJSON(t *testing.T, url, origin, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

const editData = `{"base":"main","head":"HEAD","stations":[{"id":"a","name":"A","outside":false,"changes":[{"path":"pkg/a.py","status":"M"}]}],"edges":[],"unowned":[],"ambiguous":[],"hidden":0,"total":1}`

func writeEditPage(t *testing.T, page string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(page), 0o755)
	html := `<html><script id="diffora-data" type="application/json">` + editData + `</script></html>`
	if err := os.WriteFile(page, []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAuthorsMapEditChangesTheStationFileInPlace(t *testing.T) {
	s, ts := newTestServer(t)
	fileTestRepo(t, s)
	file := filepath.Join(s.cache, "repos", "o", "r", ".diffora", "stations.yaml")
	os.MkdirAll(filepath.Dir(file), 0o755)
	orig := "stations:\n  # the code\n  - {id: a, name: A, group: G, files: [\"pkg/**\"]}\n  - {id: b, name: B, group: G, files: [\"logo.bin\"]}\n\nedges:\n  - {from: a, to: b}   # because\n"
	os.WriteFile(file, []byte(orig), 0o644)
	page := s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 5})
	writeEditPage(t, page)
	url := ts.URL + "/api/edit/stations/o/r/5"

	if code, out := postJSON(t, url, ts.URL, `{"ops":{"rename":[{"id":"a","name":"Alpha"}],"relabel":[{"from":"a","to":"b","label":"uses"}]}}`); code != 200 {
		t.Fatalf("edit: %d %s", code, out)
	}
	got, _ := os.ReadFile(file)
	for _, want := range []string{`name: "Alpha"`, `label: "uses"}   # because`, "# the code"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("station file lacks %q:\n%s", want, got)
		}
	}
	if kept, _ := os.ReadFile(file + ".orig"); string(kept) != orig {
		t.Error("the file as it was should be kept beside it")
	}
	if _, err := os.Stat(page); err == nil {
		t.Error("the page should be dropped so the next visit rebuilds it")
	}
	// A change that would break the file is refused and nothing is written.
	writeEditPage(t, page)
	before, _ := os.ReadFile(file)
	long := strings.Repeat("x", 40)
	if code, out := postJSON(t, url, ts.URL, `{"ops":{"rename":[{"id":"a","name":"`+long+`"}]}}`); code != 422 || !strings.Contains(out, "valid") {
		t.Errorf("an invalid name: %d %s", code, out)
	}
	if code, _ := postJSON(t, url, ts.URL, `{"ops":{}}`); code != 422 {
		t.Errorf("nothing to change: %d", code)
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Error("a refused edit changed the station file")
	}
}

func TestOneSaveWritesTheReviewThenTheStationFile(t *testing.T) {
	s, ts := newTestServer(t)
	file := stationEditRepo(t, s)
	review := `{"stories":[{"title":"The change","why":"It adds a.","files":["pkg/a.py"]}],"review":{"summary":"Both tabs."}}`
	if code, out := postJSON(t, ts.URL+"/api/edit/review/o/r/5", ts.URL, review); code != 200 {
		t.Fatalf("review: %d %s", code, out)
	}
	if code, out := postJSON(t, ts.URL+"/api/edit/stations/o/r/5", ts.URL, `{"ops":{"rename":[{"id":"a","name":"Alpha"}]}}`); code != 200 {
		t.Fatalf("stations after the review: %d %s", code, out)
	}
	if got, _ := os.ReadFile(file); !strings.Contains(string(got), "Alpha") {
		t.Errorf("the rename was not saved:\n%s", got)
	}
	if code, _ := postJSON(t, ts.URL+"/api/edit/stations/o/r/77", ts.URL, `{"ops":{"rename":[{"id":"a","name":"Beta"}]}}`); code == 200 {
		t.Error("a PR that was never opened took a station edit")
	}
}

func TestAuthorAddsAStationInANewZoneWithALine(t *testing.T) {
	s, ts := newTestServer(t)
	fileTestRepo(t, s)
	file := filepath.Join(s.cache, "repos", "o", "r", ".diffora", "stations.yaml")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("stations:\n  - {id: a, name: A, group: G, files: [\"pkg/**\"]}\n  - {id: b, name: B, group: G, files: [\"logo.bin\"]}\n\nedges:\n  - {from: a, to: b}\n"), 0o644)
	writeEditPage(t, s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 5}))
	url := ts.URL + "/api/edit/stations/o/r/5"

	body := `{"ops":{"addStation":[{"id":"mail","name":"Mail service","group":"Vendors"}],"addEdge":[{"from":"a","to":"mail","label":"sends"}]}}`
	if code, out := postJSON(t, url, ts.URL, body); code != 200 {
		t.Fatalf("add: %d %s", code, out)
	}
	got, _ := os.ReadFile(file)
	for _, want := range []string{`{id: mail, name: "Mail service", group: "Vendors"}`, `{from: a, to: mail, label: "sends"}`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("station file lacks %q:\n%s", want, got)
		}
	}
	// An inside station that takes a file another station owns is refused by the checker, and nothing changes.
	writeEditPage(t, s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 5}))
	before, _ := os.ReadFile(file)
	if code, out := postJSON(t, url, ts.URL, `{"ops":{"addStation":[{"id":"dup","name":"Dup","files":["pkg/**"]}]}}`); code != 422 || !strings.Contains(out, "valid") {
		t.Errorf("a double claim: %d %s", code, out)
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Error("a refused edit changed the station file")
	}
}

func TestAuthorsReviewEditIsSavedIntoTheRepo(t *testing.T) {
	s, ts := newTestServer(t)
	fileTestRepo(t, s)
	page := s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 5})
	writeEditPage(t, page)

	url := ts.URL + "/api/edit/review/o/r/5"
	body := `{"stories":[{"title":"The change","why":"It adds a.","files":["pkg/a.py"]}],"review":{"summary":"Edited by hand.","keyChanges":["one"],"recommendation":{"verdict":"approve","reason":"fine"}}}`

	if code, _ := postJSON(t, url, "http://evil.example", body); code != 400 {
		t.Fatalf("another site: %d, want 400", code)
	}
	if _, err := os.Stat(page); err != nil {
		t.Fatal("a refused edit must leave the page alone")
	}
	if code, out := postJSON(t, url, ts.URL, body); code != 200 {
		t.Fatalf("edit: %d %s", code, out)
	}
	if _, err := os.Stat(page); err == nil {
		t.Error("the page should be dropped so the next visit rebuilds it")
	}
	files, _ := filepath.Glob(filepath.Join(s.cache, "repos", "o", "r", ".diffora", "reviews", "*.yaml"))
	if len(files) != 1 {
		t.Fatalf("review files: %v", files)
	}
	b, _ := os.ReadFile(files[0])
	if strings.Contains(string(b), "status") {
		t.Errorf("a review file has no status:\n%s", b)
	}
	for _, want := range []string{"Edited by hand.", "The change", "pkg/a.py", `verdict: "approve"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("review file lacks %q:\n%s", want, b)
		}
	}
	// A route with no real file in it is refused, and the good file is not written over.
	writeEditPage(t, page)
	if code, _ := postJSON(t, url, ts.URL, `{"stories":[{"title":"x","why":"y","files":["nope.py"]}]}`); code != 422 {
		t.Errorf("no usable stop: %d, want 422", code)
	}
	if again, _ := os.ReadFile(files[0]); string(again) != string(b) {
		t.Error("a refused edit changed the review file")
	}
}

func TestDescriptionIsSavedWithNoRouteStops(t *testing.T) {
	s, ts := newTestServer(t)
	fileTestRepo(t, s)
	writeEditPage(t, s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 5}))
	url := ts.URL + "/api/edit/review/o/r/5"

	if code, out := postJSON(t, url, ts.URL, `{"stories":[]}`); code != 422 {
		t.Errorf("nothing to save: %d %s, want 422", code, out)
	}
	if code, out := postJSON(t, url, ts.URL, `{"stories":[],"review":{"summary":"Only a description."}}`); code != 200 {
		t.Fatalf("description only: %d %s", code, out)
	}
	files, _ := filepath.Glob(filepath.Join(s.cache, "repos", "o", "r", ".diffora", "reviews", "*.yaml"))
	if len(files) != 1 {
		t.Fatalf("review files: %v", files)
	}
	if b, _ := os.ReadFile(files[0]); !strings.Contains(string(b), "Only a description.") {
		t.Errorf("review file lacks the summary:\n%s", b)
	}
}
