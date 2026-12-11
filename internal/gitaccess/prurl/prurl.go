// Package prurl reads a GitHub pull request link. The same path works on
// diffora.dev: swap the host and keep everything after it.
package prurl

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Ref is one pull request, plus anything after the number ("files",
// "commits/<sha>") that GitHub puts in the same address.
type Ref struct {
	Owner  string
	Repo   string
	Number int
	Rest   string
}

// Path is the address on Diffora: the GitHub path unchanged.
func (r Ref) Path() string {
	p := fmt.Sprintf("/%s/%s/pull/%d", r.Owner, r.Repo, r.Number)
	if r.Rest != "" {
		p += "/" + r.Rest
	}
	return p
}

// GitHubURL is the pull request's own page on GitHub (without the tail).
func (r Ref) GitHubURL() string {
	return fmt.Sprintf("https://github.com/%s/%s/pull/%d", r.Owner, r.Repo, r.Number)
}

// Key names the pull request in file names and logs.
func (r Ref) Key() string { return fmt.Sprintf("%s/%s#%d", r.Owner, r.Repo, r.Number) }

// Error says why a link is not a pull request link. Kind is stable (the page
// picks its wording from it); Message is plain text for people.
type Error struct {
	Kind    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Kinds of Error.
const (
	KindEmpty     = "empty"
	KindNotGitHub = "not-github"
	KindNotPR     = "not-pr"
	KindIssue     = "issue"
	KindBadNumber = "bad-number"
	KindPartial   = "partial"
)

var (
	ownerRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	repoRe  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	shaRe   = regexp.MustCompile(`^[0-9a-fA-F]{4,40}$`)
)

// hosts whose path is read as a GitHub path. diffora.dev is the product;
// localhost is `diffora serve` on this machine.
func okHost(h string) bool {
	h = strings.ToLower(h)
	if i := strings.LastIndex(h, ":"); i >= 0 {
		h = h[:i]
	}
	switch h {
	case "github.com", "www.github.com", "diffora.dev", "www.diffora.dev", "localhost", "127.0.0.1":
		return true
	}
	return false
}

// Parse reads "https://github.com/o/r/pull/12", "github.com/o/r/pull/12/files",
// "diffora.dev/o/r/pull/12" and the same path on localhost.
func Parse(raw string) (Ref, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Ref{}, &Error{KindEmpty, "Paste a GitHub pull request link."}
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || !okHost(u.Host) {
		return Ref{}, &Error{KindNotGitHub, "Diffora opens github.com pull requests. Try github.com/owner/repo/pull/123"}
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segs) < 4 || segs[0] == "" {
		if len(segs) >= 3 && segs[2] != "pull" {
			return Ref{}, notPR(segs[2])
		}
		return Ref{}, &Error{KindPartial, "That link is missing the pull request number. Try github.com/owner/repo/pull/123"}
	}
	if segs[2] != "pull" {
		return Ref{}, notPR(segs[2])
	}
	if !ownerRe.MatchString(segs[0]) || !repoRe.MatchString(segs[1]) || segs[1] == "." || segs[1] == ".." {
		return Ref{}, &Error{KindNotPR, "That does not look like a GitHub repository. Try github.com/owner/repo/pull/123"}
	}
	n, err := strconv.Atoi(segs[3])
	if err != nil || n <= 0 || n > 1<<31-1 {
		return Ref{}, &Error{KindBadNumber, "The pull request number should be a whole number. Try github.com/owner/repo/pull/123"}
	}
	ref := Ref{Owner: segs[0], Repo: segs[1], Number: n}
	rest := segs[4:]
	switch {
	case len(rest) == 0:
	case len(rest) == 1 && rest[0] == "files":
		ref.Rest = "files"
	case len(rest) == 2 && rest[0] == "commits" && shaRe.MatchString(rest[1]):
		ref.Rest = "commits/" + strings.ToLower(rest[1])
	default:
		// "checks", "commits", anything else GitHub shows: open the PR itself.
	}
	return ref, nil
}

func notPR(what string) error {
	if what == "issues" {
		return &Error{KindIssue, "That is an issue, not a pull request. Try github.com/owner/repo/pull/123"}
	}
	return &Error{KindNotPR, "That is not a pull request link. Try github.com/owner/repo/pull/123"}
}
