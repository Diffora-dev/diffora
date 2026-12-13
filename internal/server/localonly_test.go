package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
	"github.com/Diffora-dev/diffora/internal/stationfile"
)

// send makes a request to ts as a browser would after DNS rebinding: Host and
// Origin both name the site the browser thinks it is on.
func send(t *testing.T, method, base, path, host, origin, body string) int {
	t.Helper()
	req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
	if host != "" {
		req.Host = host
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func port(t *testing.T, base string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	return u.Port()
}

func TestServeAnswersOnlyAtALocalAddress(t *testing.T) {
	posts := fakeGH(t)
	_, ts := newTestServer(t)
	p := port(t, ts.URL)
	evil := "evil.test:" + p
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/", ""},
		{"GET", "/api/comments/o/r/7", ""},
		{"POST", "/api/comments/o/r/7/pr", `{"body":"hi"}`},
		{"POST", "/api/edit/stations/o/r/7", `{}`},
	} {
		if code := send(t, c.method, ts.URL, c.path, evil, "http://"+evil, c.body); code != http.StatusMisdirectedRequest {
			t.Errorf("%s %s with Host %s: got %d, want 421", c.method, c.path, evil, code)
		}
	}
	if len(*posts) != 0 {
		t.Errorf("a rebinding site posted to GitHub: %v", *posts)
	}
	for _, host := range []string{"127.0.0.1:" + p, "localhost:" + p} {
		if code := send(t, "GET", ts.URL, "/", host, "", ""); code != http.StatusOK {
			t.Errorf("Host %s: got %d, want 200", host, code)
		}
	}
	if code := send(t, "GET", ts.URL, "/", "127.0.0.1:1", "", ""); code != http.StatusMisdirectedRequest {
		t.Errorf("a loopback Host with another port: got %d, want 421", code)
	}
}

func TestServeCommentsOnlyForAPROpenedHere(t *testing.T) {
	fakeGH(t)
	s, ts := newTestServer(t)
	if code := send(t, "GET", ts.URL, "/api/comments/o/r/7", "", "", ""); code == http.StatusOK {
		t.Fatalf("comments of a PR this server never opened were served")
	}
	page := s.pagePath(prurl.Ref{Owner: "o", Repo: "r", Number: 7})
	os.MkdirAll(filepath.Dir(page), 0o755)
	os.WriteFile(page, []byte("<html></html>"), 0o644)
	if code := send(t, "GET", ts.URL, "/api/comments/o/r/7", "", "", ""); code != http.StatusOK {
		t.Fatalf("comments of an opened PR: got %d, want 200", code)
	}
}

func TestLocalEditAnswersOnlyAtALocalAddress(t *testing.T) {
	dir := localEditRepo(t)
	_, ts := newLocalEdit(t, dir, func() error { return nil })
	before, _ := os.ReadFile(filepath.Join(dir, stationfile.DefaultFile))
	evil := "evil.test:" + port(t, ts.URL)
	if code := send(t, "POST", ts.URL, "/api/edit/stations/o/r/7", evil, "http://"+evil, claimScripts); code != http.StatusMisdirectedRequest {
		t.Errorf("rebinding edit: got %d, want 421", code)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, stationfile.DefaultFile)); string(after) != string(before) {
		t.Errorf("a rebinding site changed the station file")
	}
	if code := send(t, "GET", ts.URL, "/", evil, "", ""); code != http.StatusMisdirectedRequest {
		t.Errorf("rebinding read: got %d, want 421", code)
	}
}
