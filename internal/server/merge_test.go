package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess"
	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
)

type fakeMerge struct {
	pr, repo string
	mergeErr error
	puts     []string
}

func fakeMergeGH(t *testing.T, f *fakeMerge) *fakeMerge {
	t.Helper()
	oldRun, oldIn := gitaccess.GHRun, gitaccess.GHRunIn
	t.Cleanup(func() { gitaccess.GHRun, gitaccess.GHRunIn = oldRun, oldIn })
	gitaccess.GHRun = func(_ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(joined, "api repos/o/r/pulls/7 "):
			return []byte(f.pr + "\n"), nil
		case strings.HasPrefix(joined, "api repos/o/r "):
			return []byte(f.repo + "\n"), nil
		}
		t.Fatalf("unexpected gh call: %s", joined)
		return nil, nil
	}
	gitaccess.GHRunIn = func(stdin []byte, args ...string) ([]byte, error) {
		f.puts = append(f.puts, strings.Join(args, " ")+" <- "+string(stdin))
		return []byte("{}"), f.mergeErr
	}
	return f
}

const (
	openPR   = `{"state":"open","merged":false,"head":"abc123","base":"main"}`
	mergedPR = `{"state":"closed","merged":true,"head":"abc123","base":"main"}`
	allThree = `{"allow_merge_commit":true,"allow_squash_merge":true,"allow_rebase_merge":true}`
)

func doMerge(method, path, body string, sameOrigin bool, allow func(prurl.Ref) bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:1"
	if sameOrigin {
		req.Header.Set("Origin", "http://127.0.0.1:1")
	}
	w := httptest.NewRecorder()
	handleMerge(w, req, allow)
	return w
}

func readState(t *testing.T, w *httptest.ResponseRecorder) mergeState {
	t.Helper()
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var s mergeState
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMergeStateListsAllowedMethodsInGitHubsOrder(t *testing.T) {
	fakeMergeGH(t, &fakeMerge{pr: openPR, repo: `{"allow_merge_commit":false,"allow_squash_merge":true,"allow_rebase_merge":true}`})
	s := readState(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR))
	if s.State != "open" || s.Head != "abc123" || s.Base != "main" {
		t.Errorf("got %+v", s)
	}
	if strings.Join(s.Methods, ",") != "squash,rebase" || s.DefaultMethod != "squash" {
		t.Errorf("methods %v default %q", s.Methods, s.DefaultMethod)
	}
}

func TestMergeStateSaysMergedForAPRMergedOnGitHub(t *testing.T) {
	fakeMergeGH(t, &fakeMerge{pr: mergedPR, repo: allThree})
	if s := readState(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR)); s.State != "merged" {
		t.Errorf("got %+v", s)
	}
}

func TestMergeStateLeavesHiddenSettingsToGitHub(t *testing.T) {
	fakeMergeGH(t, &fakeMerge{pr: openPR, repo: `{"allow_merge_commit":null,"allow_squash_merge":null,"allow_rebase_merge":null}`})
	s := readState(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR))
	if strings.Join(s.Methods, ",") != "merge,squash,rebase" || s.DefaultMethod != "merge" {
		t.Errorf("methods %v default %q", s.Methods, s.DefaultMethod)
	}
}

func TestMergeSendsMethodAndHead(t *testing.T) {
	f := fakeMergeGH(t, &fakeMerge{pr: openPR, repo: allThree})
	if s := readState(t, doMerge("POST", "/api/merge/o/r/7", `{"method":"squash","head":"abc123"}`, true, anyPR)); s.State != "merged" {
		t.Errorf("got %+v", s)
	}
	if len(f.puts) != 1 {
		t.Fatalf("puts: %v", f.puts)
	}
	for _, want := range []string{"--method PUT repos/o/r/pulls/7/merge", `"merge_method":"squash"`, `"sha":"abc123"`} {
		if !strings.Contains(f.puts[0], want) {
			t.Errorf("missing %s in %s", want, f.puts[0])
		}
	}
}

func TestMergeOfAPRSomeoneJustMergedSaysMerged(t *testing.T) {
	f := fakeMergeGH(t, &fakeMerge{pr: mergedPR, repo: allThree})
	if s := readState(t, doMerge("POST", "/api/merge/o/r/7", `{"method":"merge","head":"abc123"}`, true, anyPR)); s.State != "merged" {
		t.Errorf("got %+v", s)
	}
	if len(f.puts) != 0 {
		t.Errorf("merged twice: %v", f.puts)
	}
}

func mergeError(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var e struct{ Error string }
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return e.Error
}

func TestMergeOnAMovedHeadIsRefusedWithTheReloadMessage(t *testing.T) {
	fakeMergeGH(t, &fakeMerge{pr: openPR, repo: allThree, mergeErr: errors.New("gh api --method PUT repos/o/r/pulls/7/merge --input -: gh: Head branch was modified. Review and try the merge again. (HTTP 409)")})
	if got := mergeError(t, doMerge("POST", "/api/merge/o/r/7", `{"method":"merge","head":"old999"}`, true, anyPR)); got != "New commits arrived, reload to see them" {
		t.Errorf("got %q", got)
	}
}

func TestOtherMergeRefusalsAreShownInPlainWords(t *testing.T) {
	fakeMergeGH(t, &fakeMerge{pr: openPR, repo: allThree, mergeErr: errors.New("gh api --method PUT repos/o/r/pulls/7/merge --input -: gh: Pull Request is not mergeable (HTTP 405)")})
	if got := mergeError(t, doMerge("POST", "/api/merge/o/r/7", `{"method":"merge","head":"abc123"}`, true, anyPR)); got != "GitHub refused the merge: Pull Request is not mergeable" {
		t.Errorf("got %q", got)
	}
}

func TestMergeWithoutGHGivesTheReviewFlowsMessage(t *testing.T) {
	oldRun := gitaccess.GHRun
	t.Cleanup(func() { gitaccess.GHRun = oldRun })
	missing := errors.New("the GitHub CLI (gh) is not installed; install it from https://cli.github.com and run `gh auth login`")
	gitaccess.GHRun = func(string, ...string) ([]byte, error) { return nil, missing }
	if got := mergeError(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR)); got != missing.Error() {
		t.Errorf("got %q", got)
	}
}

func TestMergeNeedsTheServedPageAndTheServedPR(t *testing.T) {
	f := fakeMergeGH(t, &fakeMerge{pr: openPR, repo: allThree})
	if w := doMerge("POST", "/api/merge/o/r/7", `{"method":"merge","head":"abc123"}`, false, anyPR); w.Code != http.StatusBadRequest {
		t.Errorf("a cross-site merge got %d", w.Code)
	}
	only := func(r prurl.Ref) bool { return r.Number == 8 }
	for _, m := range []string{"GET", "POST"} {
		if w := doMerge(m, "/api/merge/o/r/7", `{"method":"merge","head":"abc123"}`, true, only); w.Code != http.StatusBadRequest {
			t.Errorf("%s on another PR got %d", m, w.Code)
		}
	}
	if len(f.puts) != 0 {
		t.Errorf("merged anyway: %v", f.puts)
	}
}
