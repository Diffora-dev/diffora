package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Diffora-dev/diffora/internal/gitaccess"
	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
)

const mergePath = "/api/merge/"

type mergeState struct {
	State         string                   `json:"state"`
	Methods       []string                 `json:"methods"`
	DefaultMethod string                   `json:"defaultMethod"`
	Head          string                   `json:"head"`
	Base          string                   `json:"base"`
	CanMerge      bool                     `json:"canMerge"`
	Blocked       string                   `json:"blocked"`
	URL           string                   `json:"url"`
	Messages      map[string]commitMessage `json:"messages"`
}

type commitMessage struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// shortcut: reads the first 100 checks only, page through if a required check can sit past them.
const mergeFactsQuery = `query($owner: String!, $repo: String!, $number: Int!) {
  repository(owner: $owner, name: $repo) {
    viewerPermission
    pullRequest(number: $number) {
      url isDraft mergeable mergeStateStatus reviewDecision isMergeQueueEnabled
      commits(last: 1) { nodes { commit { statusCheckRollup { contexts(first: 100) { nodes {
        ... on CheckRun { name status conclusion isRequired(pullRequestNumber: $number) }
        ... on StatusContext { context state isRequired(pullRequestNumber: $number) }
      } } } } } }
    }
  }
  mss: __type(name: "MergeStateStatus") { enumValues { name description } }
}`

const mergeFactsJQ = `.data.repository as $r | $r.pullRequest as $p | {permission: $r.viewerPermission, url: $p.url,
  draft: $p.isDraft, mergeable: $p.mergeable, status: $p.mergeStateStatus, review: $p.reviewDecision, queue: $p.isMergeQueueEnabled,
  checks: [$p.commits.nodes[].commit.statusCheckRollup.contexts.nodes[]? | select(.isRequired) | {name: (.name // .context), result: (.conclusion // .status // .state)}],
  says: (.data.mss.enumValues | map({key: .name, value: .description}) | from_entries)}`

type mergeFacts struct {
	Permission, URL, Mergeable, Status, Review string
	Draft, Queue                               bool
	Checks                                     []struct{ Name, Result string }
	Says                                       map[string]string
}

func (f mergeFacts) blockedReason(base string) string {
	switch {
	case f.Draft:
		return "This PR is still a draft"
	case f.Mergeable == "CONFLICTING" || f.Status == "DIRTY":
		return "This branch has conflicts with " + base
	case f.Queue:
		return "This repo merges through a merge queue"
	case slices.Contains([]string{"CLEAN", "HAS_HOOKS", "UNSTABLE", "UNKNOWN"}, f.Status):
		return "" // UNKNOWN: GitHub is still working it out, so let the merge try
	case f.Status == "BLOCKED":
		for _, c := range f.Checks {
			switch c.Result {
			case "SUCCESS", "NEUTRAL", "SKIPPED":
			case "QUEUED", "IN_PROGRESS", "PENDING", "EXPECTED", "WAITING", "REQUESTED":
				return fmt.Sprintf("The required check %q has not finished", c.Name)
			default:
				return fmt.Sprintf("The required check %q is failing", c.Name)
			}
		}
		if f.Review == "REVIEW_REQUIRED" || f.Review == "CHANGES_REQUESTED" {
			return "This PR needs an approving review"
		}
	}
	return f.Says[f.Status]
}

const (
	defaultMergeBody   = "PR_TITLE"
	defaultSquashTitle = "COMMIT_OR_PR_TITLE"
	defaultSquashBody  = "COMMIT_MESSAGES"
)

func fetchMergeState(ref prurl.Ref) (mergeState, error) {
	base := fmt.Sprintf("repos/%s/%s", ref.Owner, ref.Repo)
	var pr struct {
		State                           string `json:"state"`
		Merged                          bool   `json:"merged"`
		Head, Base, Title, Body, Branch string
	}
	raw, err := gitaccess.GHRun(".", "api", fmt.Sprintf("%s/pulls/%d", base, ref.Number), "--jq", `{state, merged, head: .head.sha, base: .base.ref, title, body, branch: (.head.label | sub(":"; "/"))}`)
	if err != nil {
		return mergeState{}, err
	}
	if err := json.Unmarshal(raw, &pr); err != nil {
		return mergeState{}, fmt.Errorf("could not read GitHub's pull request: %v", err)
	}
	s := mergeState{State: pr.State, Methods: []string{}, Head: pr.Head, Base: pr.Base, Messages: map[string]commitMessage{}}
	if pr.Merged {
		s.State = "merged"
	}
	if s.State != "open" {
		return s, nil
	}
	var f mergeFacts
	raw, err = gitaccess.GHRun(".", "api", "graphql", "-F", "owner="+ref.Owner, "-F", "repo="+ref.Repo, "-F", fmt.Sprintf("number=%d", ref.Number), "-f", "query="+mergeFactsQuery, "--jq", mergeFactsJQ)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return s, fmt.Errorf("could not read GitHub's merge state: %v", err)
	}
	s.CanMerge = slices.Contains([]string{"WRITE", "MAINTAIN", "ADMIN"}, f.Permission)
	s.Blocked, s.URL = f.blockedReason(s.Base), f.URL
	// GitHub hides these settings (null) from people without write access; then let GitHub decide.
	var repo struct {
		Merge       *bool  `json:"allow_merge_commit"`
		Squash      *bool  `json:"allow_squash_merge"`
		Rebase      *bool  `json:"allow_rebase_merge"`
		SquashTitle string `json:"squash_merge_commit_title"`
		SquashBody  string `json:"squash_merge_commit_message"`
		MergeTitle  string `json:"merge_commit_title"`
		MergeBody   string `json:"merge_commit_message"`
	}
	raw, err = gitaccess.GHRun(".", "api", base, "--jq", "{allow_merge_commit, allow_squash_merge, allow_rebase_merge, squash_merge_commit_title, squash_merge_commit_message, merge_commit_title, merge_commit_message}")
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(raw, &repo); err != nil {
		return s, fmt.Errorf("could not read the repo's merge settings: %v", err)
	}
	for _, m := range []struct {
		name  string
		allow *bool
	}{{"merge", repo.Merge}, {"squash", repo.Squash}, {"rebase", repo.Rebase}} {
		if m.allow == nil || *m.allow {
			s.Methods = append(s.Methods, m.name)
		}
	}
	if len(s.Methods) > 0 {
		s.DefaultMethod = s.Methods[0]
	}
	if slices.Contains(s.Methods, "merge") {
		m := commitMessage{Title: fmt.Sprintf("Merge pull request #%d from %s", ref.Number, pr.Branch)}
		if repo.MergeTitle == "PR_TITLE" {
			m.Title = pr.Title
		}
		switch cmp.Or(repo.MergeBody, defaultMergeBody) {
		case "PR_TITLE":
			m.Body = pr.Title
		case "PR_BODY":
			m.Body = pr.Body
		}
		s.Messages["merge"] = m
	}
	if slices.Contains(s.Methods, "squash") {
		titleSetting, bodySetting := cmp.Or(repo.SquashTitle, defaultSquashTitle), cmp.Or(repo.SquashBody, defaultSquashBody)
		var commits []string
		if titleSetting == "COMMIT_OR_PR_TITLE" || bodySetting == "COMMIT_MESSAGES" {
			// shortcut: first 100 commits only, page through if PRs that long matter.
			raw, err := gitaccess.GHRun(".", "api", fmt.Sprintf("%s/pulls/%d/commits?per_page=100", base, ref.Number), "--jq", "[.[].commit.message]")
			if err != nil {
				return s, err
			}
			if err := json.Unmarshal(raw, &commits); err != nil {
				return s, fmt.Errorf("could not read the pull request's commits: %v", err)
			}
		}
		m := commitMessage{Title: pr.Title}
		one := len(commits) == 1
		var oneTitle, oneBody string
		if one {
			oneTitle, oneBody, _ = strings.Cut(commits[0], "\n")
		}
		if titleSetting == "COMMIT_OR_PR_TITLE" && one {
			m.Title = oneTitle
		}
		m.Title += fmt.Sprintf(" (#%d)", ref.Number)
		switch bodySetting {
		case "PR_BODY":
			m.Body = pr.Body
		case "COMMIT_MESSAGES":
			if one {
				m.Body = strings.TrimSpace(oneBody)
				break
			}
			for i, c := range commits {
				commits[i] = "* " + c
			}
			m.Body = strings.Join(commits, "\n\n")
		}
		s.Messages["squash"] = m
	}
	return s, nil
}

func handleMerge(w http.ResponseWriter, r *http.Request, allow func(prurl.Ref) bool, built func(prurl.Ref) (string, error), stale func(prurl.Ref)) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, mergePath), "/"), "/")
	ref, ok := servedRef(parts, allow)
	if !ok || len(parts) != 3 {
		http.Error(w, "bad merge address", http.StatusBadRequest)
		return
	}
	fail := func(err error) {
		if err == errNewCommits {
			stale(ref)
		}
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
	}
	switch r.Method {
	case http.MethodGet:
		s, err := fetchMergeState(ref)
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, s)
		return
	case http.MethodPost:
		if !sameOrigin(r) {
			http.Error(w, "bad merge address", http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var q struct{ Method, Head, Title, Message string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&q); err != nil || q.Head == "" || !slices.Contains([]string{"merge", "squash", "rebase"}, q.Method) {
		fail(errors.New("could not read the merge request"))
		return
	}
	head, err := built(ref)
	if err != nil {
		fail(err)
		return
	}
	if q.Head != head {
		fail(errNewCommits)
		return
	}
	// sha makes GitHub refuse the merge if commits arrived since the page was built.
	body := map[string]string{"merge_method": q.Method, "sha": head}
	if q.Method != "rebase" {
		body["commit_message"] = q.Message
		if q.Title != "" {
			body["commit_title"] = q.Title
		}
	}
	if err := ghSendJSON("PUT", fmt.Sprintf("repos/%s/%s/pulls/%d/merge", ref.Owner, ref.Repo, ref.Number), body); err != nil {
		var pr struct{ Merged bool }
		if raw, gerr := gitaccess.GHRun(".", "api", fmt.Sprintf("repos/%s/%s/pulls/%d", ref.Owner, ref.Repo, ref.Number), "--jq", "{merged}"); gerr != nil || json.Unmarshal(raw, &pr) != nil || !pr.Merged {
			fail(mergeRefusal(err))
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"state": "merged"})
}

var errNewCommits = errors.New("New commits arrived, reload to see them")

// mergeRefusal puts GitHub's answer in plain words. gh ends an HTTP error with
// "gh: <GitHub's message> (HTTP <code>)"; anything else (gh missing, signed out) passes as is.
func mergeRefusal(err error) error {
	msg := err.Error()
	i, j := strings.LastIndex(msg, "gh: "), strings.LastIndex(msg, " (HTTP ")
	switch {
	case i < 0 || j < i:
		return err
	case strings.HasSuffix(msg, "(HTTP 409)"):
		return errNewCommits
	}
	return fmt.Errorf("GitHub refused the merge: %s", msg[i+4:j])
}
