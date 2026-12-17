package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess"
	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
)

type fakeMerge struct {
	pr, repo, commits, gql string
	mergeErr               error
	gets, puts             []string
}

func fakeMergeGH(t *testing.T, f *fakeMerge) *fakeMerge {
	t.Helper()
	oldRun, oldIn := gitaccess.GHRun, gitaccess.GHRunIn
	t.Cleanup(func() { gitaccess.GHRun, gitaccess.GHRunIn = oldRun, oldIn })
	gitaccess.GHRun = func(_ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		f.gets = append(f.gets, joined)
		switch {
		case strings.HasPrefix(joined, "api repos/o/r/pulls/7/commits"):
			return []byte(cmp.Or(f.commits, "[]") + "\n"), nil
		case strings.HasPrefix(joined, "api repos/o/r/pulls/7 "):
			return []byte(f.pr + "\n"), nil
		case strings.HasPrefix(joined, "api repos/o/r "):
			return []byte(f.repo + "\n"), nil
		case strings.HasPrefix(joined, "api graphql ") && strings.Contains(joined, "-F owner=o -F repo=r -F number=7 "):
			return []byte(f.gql + "\n"), nil
		}
		t.Fatalf("unexpected gh call: %s", joined)
		return nil, nil
	}
	gitaccess.GHRunIn = func(stdin []byte, args ...string) ([]byte, error) {
		f.puts = append(f.puts, strings.Join(args, " ")+" <- "+string(stdin))
		var pr struct{ Head string }
		var sent struct{ Sha string }
		_ = json.Unmarshal([]byte(f.pr), &pr)
		_ = json.Unmarshal(stdin, &sent)
		if sent.Sha != pr.Head {
			return nil, errors.New("gh api --method PUT repos/o/r/pulls/7/merge --input -: gh: Head branch was modified. Review and try the merge again. (HTTP 409)")
		}
		return []byte("{}"), f.mergeErr
	}
	return f
}

const (
	pageHead = "abc123"
	openPR   = `{"state":"open","merged":false,"head":"abc123","base":"main","title":"Add login","body":"Why we need it","branch":"ann/login"}`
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
	handleMerge(w, req, allow, func(prurl.Ref) (string, error) { return pageHead, nil }, func(prurl.Ref) {})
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
	fakeMergeGH(t, &fakeMerge{pr: openPR, repo: `{"allow_merge_commit":false,"allow_squash_merge":true,"allow_rebase_merge":true}`, gql: canMerge})
	s := readState(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR))
	if s.State != "open" || s.Head != "abc123" || s.Base != "main" {
		t.Errorf("got %+v", s)
	}
	if strings.Join(s.Methods, ",") != "squash,rebase" || s.DefaultMethod != "squash" {
		t.Errorf("methods %v default %q", s.Methods, s.DefaultMethod)
	}
}

func TestMergeStateSaysMergedForAPRMergedOnGitHub(t *testing.T) {
	f := fakeMergeGH(t, &fakeMerge{pr: mergedPR})
	if s := readState(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR)); s.State != "merged" {
		t.Errorf("got %+v", s)
	}
	if len(f.gets) != 1 {
		t.Errorf("read more than the PR: %v", f.gets)
	}
}

func TestMergeStateLeavesHiddenSettingsToGitHub(t *testing.T) {
	fakeMergeGH(t, &fakeMerge{pr: openPR, repo: `{"allow_merge_commit":null,"allow_squash_merge":null,"allow_rebase_merge":null}`, gql: canMerge})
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
	if len(f.puts) != 1 || len(f.gets) != 0 {
		t.Fatalf("gets %v puts %v", f.gets, f.puts)
	}
	for _, want := range []string{"--method PUT repos/o/r/pulls/7/merge", `"merge_method":"squash"`, `"sha":"abc123"`} {
		if !strings.Contains(f.puts[0], want) {
			t.Errorf("missing %s in %s", want, f.puts[0])
		}
	}
}

func TestMergeOfAPRSomeoneJustMergedSaysMerged(t *testing.T) {
	fakeMergeGH(t, &fakeMerge{pr: mergedPR, mergeErr: errors.New("gh api --method PUT repos/o/r/pulls/7/merge --input -: gh: Pull Request is not mergeable (HTTP 405)")})
	if s := readState(t, doMerge("POST", "/api/merge/o/r/7", `{"method":"merge","head":"abc123"}`, true, anyPR)); s.State != "merged" {
		t.Errorf("got %+v", s)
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

func TestMergeOfAPageOlderThanGitHubsHeadIsRefused(t *testing.T) {
	fakeMergeGH(t, &fakeMerge{pr: strings.Replace(openPR, pageHead, "new456", 1), repo: allThree, gql: canMerge})
	head := readState(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR)).Head
	for _, h := range []string{head, pageHead} {
		if got := mergeError(t, doMerge("POST", "/api/merge/o/r/7", `{"method":"merge","head":"`+h+`"}`, true, anyPR)); got != "New commits arrived, reload to see them" {
			t.Errorf("head %s: got %q", h, got)
		}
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

var canMerge = factsJSON(nil)

func factsJSON(over map[string]any) string {
	m := map[string]any{
		"permission": "WRITE", "url": "https://github.com/o/r/pull/7", "draft": false, "mergeable": "MERGEABLE",
		"status": "CLEAN", "review": nil, "queue": false, "checks": []any{},
		"says": map[string]string{"BEHIND": "The head ref is out of date.", "BLOCKED": "The merge is blocked."},
	}
	for k, v := range over {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func TestMergeStateOfAPRThatCanMergeHasNoBlockedReason(t *testing.T) {
	fakeMergeGH(t, &fakeMerge{pr: openPR, repo: allThree, gql: canMerge})
	s := readState(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR))
	if s.Blocked != "" || s.URL != "https://github.com/o/r/pull/7" {
		t.Errorf("got %+v", s)
	}
}

func TestMergeStateSaysWhetherTheViewerCanMerge(t *testing.T) {
	for perm, want := range map[any]bool{"WRITE": true, "MAINTAIN": true, "ADMIN": true, "READ": false, "TRIAGE": false, nil: false} {
		t.Run(fmt.Sprint(perm), func(t *testing.T) {
			fakeMergeGH(t, &fakeMerge{pr: openPR, repo: allThree, gql: factsJSON(map[string]any{"permission": perm})})
			if s := readState(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR)); s.CanMerge != want {
				t.Errorf("canMerge %v, want %v", s.CanMerge, want)
			}
		})
	}
}

func TestMergeStateSaysWhyGitHubWontMerge(t *testing.T) {
	check := func(name, result string) []any { return []any{map[string]string{"name": name, "result": result}} }
	for _, c := range []struct {
		name string
		over map[string]any
		want string
	}{
		{"draft", map[string]any{"draft": true, "status": "BLOCKED"}, "This PR is still a draft"},
		{"conflict", map[string]any{"mergeable": "CONFLICTING", "status": "DIRTY"}, "This branch has conflicts with main"},
		{"failing check", map[string]any{"status": "BLOCKED", "checks": check("build", "FAILURE")}, `The required check "build" is failing`},
		{"pending check", map[string]any{"status": "BLOCKED", "checks": check("lint", "IN_PROGRESS")}, `The required check "lint" has not finished`},
		{"passing check, missing review", map[string]any{"status": "BLOCKED", "checks": check("build", "SUCCESS"), "review": "REVIEW_REQUIRED"}, "This PR needs an approving review"},
		{"changes requested", map[string]any{"status": "BLOCKED", "review": "CHANGES_REQUESTED"}, "This PR needs an approving review"},
		{"merge queue", map[string]any{"queue": true}, "This repo merges through a merge queue"},
		{"unknown blocked state", map[string]any{"status": "BEHIND"}, "The head ref is out of date."},
		{"blocked for a reason Diffora can't see", map[string]any{"status": "BLOCKED"}, "The merge is blocked."},
		{"not computed yet", map[string]any{"status": "UNKNOWN", "mergeable": "UNKNOWN"}, ""},
		{"non-required check failing", map[string]any{"status": "UNSTABLE"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeMergeGH(t, &fakeMerge{pr: openPR, repo: allThree, gql: factsJSON(c.over)})
			if s := readState(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR)); s.Blocked != c.want {
				t.Errorf("blocked %q, want %q", s.Blocked, c.want)
			}
		})
	}
}

func TestMergeMessagesFollowTheRepoSettings(t *testing.T) {
	two := `["Add form\n\nThe fields","Fix typo"]`
	for _, c := range []struct {
		name, settings, commits string
		squash, merge           commitMessage
	}{
		{"PR title and body", `"squash_merge_commit_title":"PR_TITLE","squash_merge_commit_message":"PR_BODY","merge_commit_title":"PR_TITLE","merge_commit_message":"PR_BODY"`, "",
			commitMessage{"Add login (#7)", "Why we need it"}, commitMessage{"Add login", "Why we need it"}},
		{"classic, two commits", `"squash_merge_commit_title":"COMMIT_OR_PR_TITLE","squash_merge_commit_message":"COMMIT_MESSAGES","merge_commit_title":"MERGE_MESSAGE","merge_commit_message":"PR_TITLE"`, two,
			commitMessage{"Add login (#7)", "* Add form\n\nThe fields\n\n* Fix typo"}, commitMessage{"Merge pull request #7 from ann/login", "Add login"}},
		{"one commit uses its own message", `"squash_merge_commit_title":"COMMIT_OR_PR_TITLE","squash_merge_commit_message":"COMMIT_MESSAGES","merge_commit_title":"MERGE_MESSAGE","merge_commit_message":"BLANK"`, `["Add form\n\nThe fields"]`,
			commitMessage{"Add form (#7)", "The fields"}, commitMessage{"Merge pull request #7 from ann/login", ""}},
		{"blank", `"squash_merge_commit_title":"PR_TITLE","squash_merge_commit_message":"BLANK","merge_commit_title":"PR_TITLE","merge_commit_message":"BLANK"`, "",
			commitMessage{"Add login (#7)", ""}, commitMessage{"Add login", ""}},
		{"hidden settings", `"squash_merge_commit_title":null,"squash_merge_commit_message":null,"merge_commit_title":null,"merge_commit_message":null`, two,
			commitMessage{"Add login (#7)", "* Add form\n\nThe fields\n\n* Fix typo"}, commitMessage{"Merge pull request #7 from ann/login", "Add login"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeMergeGH(t, &fakeMerge{pr: openPR, repo: `{"allow_merge_commit":true,"allow_squash_merge":true,"allow_rebase_merge":true,` + c.settings + `}`, commits: c.commits, gql: canMerge})
			s := readState(t, doMerge("GET", "/api/merge/o/r/7", "", false, anyPR))
			if s.Messages["squash"] != c.squash || s.Messages["merge"] != c.merge {
				t.Errorf("squash %+v merge %+v", s.Messages["squash"], s.Messages["merge"])
			}
			if _, ok := s.Messages["rebase"]; ok {
				t.Errorf("rebase got a message: %+v", s.Messages)
			}
		})
	}
}

func TestMergeSendsTheEditedMessage(t *testing.T) {
	f := fakeMergeGH(t, &fakeMerge{pr: openPR, repo: allThree})
	readState(t, doMerge("POST", "/api/merge/o/r/7", `{"method":"squash","head":"abc123","title":"Login page (#7)","message":"Edited body"}`, true, anyPR))
	for _, want := range []string{`"commit_title":"Login page (#7)"`, `"commit_message":"Edited body"`} {
		if !strings.Contains(f.puts[0], want) {
			t.Errorf("missing %s in %s", want, f.puts[0])
		}
	}
}

func TestRebaseSendsNoMessage(t *testing.T) {
	f := fakeMergeGH(t, &fakeMerge{pr: openPR, repo: allThree})
	readState(t, doMerge("POST", "/api/merge/o/r/7", `{"method":"rebase","head":"abc123","title":"ignored","message":"ignored"}`, true, anyPR))
	if strings.Contains(f.puts[0], "commit_") {
		t.Errorf("rebase sent a message: %s", f.puts[0])
	}
}

func TestReloadAfterANewCommitsRefusalRebuildsThePageSoMergeWorks(t *testing.T) {
	s, ts := newTestServer(t)
	ref := prurl.Ref{Owner: "o", Repo: "r", Number: 7}
	dir := repoDir(s.cache, ref)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	commit := func(msg string) string {
		gitOut(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--allow-empty", "-qm", msg)
		return strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	}
	gitOut(t, dir, "init", "-q")
	old, latest := commit("old"), commit("new")
	gitOut(t, dir, "update-ref", "refs/diffora/pr/7/head", old)
	page := s.pagePath(ref)
	if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("<html>built at "+old+"</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.build = func(_ prurl.Ref, out string, _ func(string)) error {
		gitOut(t, dir, "update-ref", "refs/diffora/pr/7/head", latest)
		return os.WriteFile(out, []byte("<html>built at "+latest+"</html>"), 0o644)
	}
	fakeMergeGH(t, &fakeMerge{pr: strings.Replace(openPR, pageHead, latest, 1), repo: allThree})
	merge := func(head string) string {
		_, body := postJSON(t, ts.URL+"/api/merge/o/r/7", ts.URL, `{"method":"merge","head":"`+head+`"}`)
		return body
	}

	if got := merge(old); !strings.Contains(got, "New commits arrived, reload to see them") {
		t.Fatalf("first merge: %s", got)
	}
	get(t, ts.URL+"/o/r/pull/7")
	waitFor(t, "rebuilt page", func() bool {
		_, b := get(t, ts.URL+"/o/r/pull/7")
		return b == "<html>built at "+latest+"</html>"
	})
	if got := merge(latest); !strings.Contains(got, `"merged"`) {
		t.Fatalf("merge after reload: %s", got)
	}
}
