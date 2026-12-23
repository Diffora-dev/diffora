package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess"
	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
)

// fakeGH stands in for gh: it answers the list endpoints and records the posts.
func fakeGH(t *testing.T) (posts *[]string) {
	t.Helper()
	oldRun, oldIn := gitaccess.GHRun, gitaccess.GHRunIn
	t.Cleanup(func() { gitaccess.GHRun, gitaccess.GHRunIn = oldRun, oldIn })
	posts = &[]string{}
	gitaccess.GHRun = func(_ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(joined, "api user"):
			return []byte("me\n"), nil
		case strings.Contains(joined, "/pulls/7 --jq"):
			return []byte("abc123\n"), nil
		case strings.Contains(joined, "/issues/7/comments"):
			return []byte(`{"id":1,"user":"ann","body":"nice","created_at":"2026-01-01T10:00:00Z","path":null,"line":null}` + "\n" +
				`{"id":2,"user":"me","body":"thanks","created_at":"2026-01-01T11:00:00Z"}` + "\n"), nil
		case strings.Contains(joined, "/pulls/7/comments"):
			return []byte(`{"id":10,"user":"bob","body":"timeout?","created_at":"2026-01-01T12:00:00Z","path":"a.py","line":null,"original_line":25,"side":"RIGHT","in_reply_to_id":null}` + "\n" +
				`{"id":11,"user":"me","body":"yes","created_at":"2026-01-01T13:00:00Z","path":"a.py","line":25,"side":"RIGHT","in_reply_to_id":10}` + "\n"), nil
		}
		t.Fatalf("unexpected gh call: %s", joined)
		return nil, nil
	}
	gitaccess.GHRunIn = func(stdin []byte, args ...string) ([]byte, error) {
		*posts = append(*posts, strings.Join(args, " ")+" <- "+string(stdin))
		return []byte("{}"), nil
	}
	return posts
}

func doComments(method, path, body string, sameOrigin bool, allow func(prurl.Ref) bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:1"
	if sameOrigin {
		req.Header.Set("Origin", "http://127.0.0.1:1")
	}
	w := httptest.NewRecorder()
	handleComments(w, req, allow)
	return w
}

func anyPR(prurl.Ref) bool { return true }

func TestCommentsAreReadFromBothLists(t *testing.T) {
	fakeGH(t)
	w := doComments("GET", "/api/comments/o/r/7", "", false, anyPR)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var rep commentsReply
	if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Viewer != "me" || len(rep.PR) != 2 || len(rep.Inline) != 2 {
		t.Fatalf("got %+v", rep)
	}
	if rep.PR[0].Mine || !rep.PR[1].Mine {
		t.Errorf("mine flags wrong: %+v", rep.PR)
	}
	if got := rep.Inline[0]; got.Line != 25 || got.Path != "a.py" {
		t.Errorf("an outdated comment keeps its original line: %+v", got)
	}
	if rep.Inline[1].InReplyTo != 10 {
		t.Errorf("reply lost its parent: %+v", rep.Inline[1])
	}
}

func TestPRCommentIsPostedThenListed(t *testing.T) {
	posts := fakeGH(t)
	w := doComments("POST", "/api/comments/o/r/7/pr", `{"body":"  please add a rollback note "}`, true, anyPR)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(*posts) != 1 || !strings.Contains((*posts)[0], "repos/o/r/issues/7/comments") || !strings.Contains((*posts)[0], `"body":"please add a rollback note"`) {
		t.Errorf("posts: %v", *posts)
	}
}

func TestWritesNeedTheServedPage(t *testing.T) {
	posts := fakeGH(t)
	if w := doComments("POST", "/api/comments/o/r/7/pr", `{"body":"x"}`, false, anyPR); w.Code != http.StatusBadRequest {
		t.Errorf("a cross-site write got %d", w.Code)
	}
	if len(*posts) != 0 {
		t.Errorf("posted anyway: %v", *posts)
	}
}

func TestOnlyTheServedPRIsAllowed(t *testing.T) {
	fakeGH(t)
	only := func(r prurl.Ref) bool { return r.Number == 8 }
	if w := doComments("GET", "/api/comments/o/r/7", "", false, only); w.Code != http.StatusBadRequest {
		t.Errorf("another PR got %d", w.Code)
	}
}

func TestReviewMapsVerdictAndKeepsInlineComments(t *testing.T) {
	posts := fakeGH(t)
	body := `{"event":"changes","body":"retry first","comments":[{"path":"a.py","line":25,"side":"","body":" timeout? "}]}`
	if w := doComments("POST", "/api/comments/o/r/7/review", body, true, anyPR); w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	p := (*posts)[0]
	for _, want := range []string{"repos/o/r/pulls/7/reviews", `"event":"REQUEST_CHANGES"`, `"side":"RIGHT"`, `"body":"timeout?"`, `"body":"retry first"`} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %s in %s", want, p)
		}
	}
}

func TestMultiLineCommentGoesToGitHubWithItsRange(t *testing.T) {
	posts := fakeGH(t)
	body := `{"event":"comment","comments":[{"path":"a.py","line":25,"start_line":22,"side":"LEFT","body":"these"},{"path":"a.py","line":9,"start_line":9,"body":"one"}]}`
	if w := doComments("POST", "/api/comments/o/r/7/review", body, true, anyPR); w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	p := (*posts)[0]
	for _, want := range []string{`"start_line":22`, `"start_side":"LEFT"`, `"line":25`} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %s in %s", want, p)
		}
	}
	if strings.Count(p, "start_line") != 1 {
		t.Errorf("a one-line comment must not carry a start: %s", p)
	}
	bad := `{"event":"comment","comments":[{"path":"a.py","line":3,"start_line":5,"body":"x"}]}`
	if w := doComments("POST", "/api/comments/o/r/7/review", bad, true, anyPR); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("a backwards range got %d", w.Code)
	}
}

func TestMultiLineCommentsAreRead(t *testing.T) {
	oldRun := gitaccess.GHRun
	t.Cleanup(func() { gitaccess.GHRun = oldRun })
	gitaccess.GHRun = func(_ string, args ...string) ([]byte, error) {
		j := strings.Join(args, " ")
		if strings.Contains(j, "/pulls/7/comments") {
			return []byte(`{"id":10,"user":"bob","body":"x","created_at":"2026-01-01T12:00:00Z","path":"a.py","line":25,"start_line":22,"side":"RIGHT"}` + "\n" +
				`{"id":11,"user":"bob","body":"y","created_at":"2026-01-01T12:00:00Z","path":"a.py","line":null,"original_line":8,"original_start_line":5,"side":"RIGHT"}` + "\n"), nil
		}
		return nil, nil
	}
	rep, err := fetchComments(prurl.Ref{Owner: "o", Repo: "r", Number: 7})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Inline[0].StartLine != 22 || rep.Inline[0].Line != 25 || rep.Inline[1].StartLine != 5 || rep.Inline[1].Line != 8 {
		t.Errorf("ranges lost: %+v", rep.Inline)
	}
}

func TestReviewValidation(t *testing.T) {
	posts := fakeGH(t)
	for name, body := range map[string]string{
		"unknown verdict":                 `{"event":"merge"}`,
		"changes with nothing to say":     `{"event":"changes"}`,
		"comment with nothing to say":     `{"event":"comment","body":"  "}`,
		"inline comment without a line":   `{"event":"comment","comments":[{"path":"a.py","body":"x"}]}`,
		"inline comment without any text": `{"event":"comment","comments":[{"path":"a.py","line":3,"body":" "}]}`,
	} {
		if w := doComments("POST", "/api/comments/o/r/7/review", body, true, anyPR); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: got %d", name, w.Code)
		}
	}
	if len(*posts) != 0 {
		t.Errorf("invalid reviews reached GitHub: %v", *posts)
	}
	// an approval needs no words
	if w := doComments("POST", "/api/comments/o/r/7/review", `{"event":"approve"}`, true, anyPR); w.Code != 200 {
		t.Errorf("approve got %d: %s", w.Code, w.Body)
	}
}

func TestSingleLineCommentIsPostedAtOnceOnTheLatestCommit(t *testing.T) {
	posts := fakeGH(t)
	body := `{"path":"a.py","line":25,"startLine":22,"side":"RIGHT","body":" retry? "}`
	if w := doComments("POST", "/api/comments/o/r/7/line", body, true, anyPR); w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(*posts) != 1 {
		t.Fatalf("posts: %v", *posts)
	}
	for _, want := range []string{"repos/o/r/pulls/7/comments", `"commit_id":"abc123"`, `"path":"a.py"`, `"line":25`, `"start_line":22`, `"start_side":"RIGHT"`, `"body":"retry?"`} {
		if !strings.Contains((*posts)[0], want) {
			t.Errorf("missing %s in %s", want, (*posts)[0])
		}
	}
}

func TestReplyInAThreadIsAReply(t *testing.T) {
	posts := fakeGH(t)
	if w := doComments("POST", "/api/comments/o/r/7/line", `{"inReplyTo":10,"body":"done"}`, true, anyPR); w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	p := (*posts)[0]
	if !strings.Contains(p, `"in_reply_to":10`) || strings.Contains(p, "commit_id") || strings.Contains(p, `"path"`) {
		t.Errorf("a reply carries only its parent and text: %s", p)
	}
}

func TestSingleLineCommentValidation(t *testing.T) {
	posts := fakeGH(t)
	for name, body := range map[string]string{
		"no text":         `{"path":"a.py","line":3,"body":" "}`,
		"no line":         `{"path":"a.py","body":"x"}`,
		"backwards range": `{"path":"a.py","line":3,"startLine":5,"body":"x"}`,
		"empty reply":     `{"inReplyTo":10,"body":""}`,
	} {
		if w := doComments("POST", "/api/comments/o/r/7/line", body, true, anyPR); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: got %d", name, w.Code)
		}
	}
	if w := doComments("POST", "/api/comments/o/r/7/line", `{"path":"a.py","line":3,"body":"x"}`, false, anyPR); w.Code != http.StatusBadRequest {
		t.Errorf("a cross-site write got %d", w.Code)
	}
	if len(*posts) != 0 {
		t.Errorf("invalid comments reached GitHub: %v", *posts)
	}
}
