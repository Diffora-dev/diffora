package server

import (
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
	State         string   `json:"state"`
	Methods       []string `json:"methods"`
	DefaultMethod string   `json:"defaultMethod"`
	Head          string   `json:"head"`
	Base          string   `json:"base"`
}

func fetchMergeState(ref prurl.Ref) (mergeState, error) {
	base := fmt.Sprintf("repos/%s/%s", ref.Owner, ref.Repo)
	var pr struct {
		State      string `json:"state"`
		Merged     bool   `json:"merged"`
		Head, Base string
	}
	raw, err := gitaccess.GHRun(".", "api", fmt.Sprintf("%s/pulls/%d", base, ref.Number), "--jq", "{state, merged, head: .head.sha, base: .base.ref}")
	if err != nil {
		return mergeState{}, err
	}
	if err := json.Unmarshal(raw, &pr); err != nil {
		return mergeState{}, fmt.Errorf("could not read GitHub's pull request: %v", err)
	}
	s := mergeState{State: pr.State, Methods: []string{}, Head: pr.Head, Base: pr.Base}
	if pr.Merged {
		s.State = "merged"
	}
	// GitHub hides these settings (null) from people without write access; then let GitHub decide.
	var repo struct {
		Merge  *bool `json:"allow_merge_commit"`
		Squash *bool `json:"allow_squash_merge"`
		Rebase *bool `json:"allow_rebase_merge"`
	}
	raw, err = gitaccess.GHRun(".", "api", base, "--jq", "{allow_merge_commit, allow_squash_merge, allow_rebase_merge}")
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
	return s, nil
}

func handleMerge(w http.ResponseWriter, r *http.Request, allow func(prurl.Ref) bool) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, mergePath), "/"), "/")
	ref, ok := servedRef(parts, allow)
	if !ok || len(parts) != 3 {
		http.Error(w, "bad merge address", http.StatusBadRequest)
		return
	}
	fail := func(err error) { writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()}) }
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if !sameOrigin(r) {
			http.Error(w, "bad merge address", http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s, err := fetchMergeState(ref)
	if err != nil {
		fail(err)
		return
	}
	if r.Method == http.MethodGet || s.State == "merged" {
		writeJSON(w, http.StatusOK, s)
		return
	}
	var q struct{ Method, Head string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&q); err != nil || q.Head == "" || !slices.Contains([]string{"merge", "squash", "rebase"}, q.Method) {
		fail(errors.New("could not read the merge request"))
		return
	}
	// sha makes GitHub refuse the merge if commits arrived since the page loaded.
	if err := ghSendJSON("PUT", fmt.Sprintf("repos/%s/%s/pulls/%d/merge", ref.Owner, ref.Repo, ref.Number), map[string]string{"merge_method": q.Method, "sha": q.Head}); err != nil {
		fail(mergeRefusal(err))
		return
	}
	s.State = "merged"
	writeJSON(w, http.StatusOK, s)
}

// mergeRefusal puts GitHub's answer in plain words. gh ends an HTTP error with
// "gh: <GitHub's message> (HTTP <code>)"; anything else (gh missing, signed out) passes as is.
func mergeRefusal(err error) error {
	msg := err.Error()
	i, j := strings.LastIndex(msg, "gh: "), strings.LastIndex(msg, " (HTTP ")
	switch {
	case i < 0 || j < i:
		return err
	case strings.HasSuffix(msg, "(HTTP 409)"):
		return errors.New("New commits arrived, reload to see them")
	}
	return fmt.Errorf("GitHub refused the merge: %s", msg[i+4:j])
}
