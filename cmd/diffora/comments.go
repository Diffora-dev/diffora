package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"

	"github.com/Diffora-dev/diffora/pkg/prurl"
)

// Comments on the PR, read from and written to GitHub as the signed-in gh user.
//
//	GET  /api/comments/<owner>/<repo>/<number>          the PR's conversation and inline comments
//	POST /api/comments/<owner>/<repo>/<number>/pr       {"body": "..."}  a conversation comment, posted at once
//	POST /api/comments/<owner>/<repo>/<number>/line     {"path","line","startLine","side","body"} or {"inReplyTo","body"}: one comment on code, posted at once
//	POST /api/comments/<owner>/<repo>/<number>/review   {"event": "approve|changes|comment", "body": "...",
//	                                                     "comments": [{"path","line","side","body"}]}
//
// Inline comments are drafted in the page and only reach GitHub with the review,
// the way GitHub's own "pending review" works. Nothing here touches the clone.

const commentsPath = "/api/comments/"

// ghRunIn is ghRun with a request body on stdin. A variable so tests can stand in for it.
var ghRunIn = func(stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("gh", args...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var nf *exec.Error
		if errors.As(err, &nf) {
			return nil, errors.New("the GitHub CLI (gh) is not installed; install it from https://cli.github.com and run `gh auth login`")
		}
		return nil, fmt.Errorf("gh %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// prComment is one comment, as the page draws it.
type prComment struct {
	ID        int64  `json:"id"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"createdAt"`
	Mine      bool   `json:"mine,omitempty"`
	// Inline comments only.
	Path      string `json:"path,omitempty"`
	Line      int    `json:"line,omitempty"`
	StartLine int    `json:"startLine,omitempty"` // set when the comment spans several lines: StartLine..Line
	Side      string `json:"side,omitempty"`
	InReplyTo int64  `json:"inReplyTo,omitempty"`
}

type commentsReply struct {
	Viewer string      `json:"viewer,omitempty"`
	PR     []prComment `json:"pr"`
	Inline []prComment `json:"inline"`
}

// ghItem is the part of a GitHub comment we read; jq flattens it first.
type ghItem struct {
	ID           int64  `json:"id"`
	User         string `json:"user"`
	Body         string `json:"body"`
	CreatedAt    string `json:"created_at"`
	Path         string `json:"path"`
	Line         *int   `json:"line"`
	OriginalLine *int   `json:"original_line"`
	StartLine    *int   `json:"start_line"`
	OrigStart    *int   `json:"original_start_line"`
	Side         string `json:"side"`
	InReplyTo    int64  `json:"in_reply_to_id"`
}

const itemJQ = `.[] | {id, user: .user.login, body, created_at, path, line, original_line, start_line, original_start_line, side, in_reply_to_id}`

// ghList reads every page of a list endpoint as one comment per line.
func ghList(endpoint string) ([]ghItem, error) {
	raw, err := ghRun(".", "api", "--paginate", endpoint, "--jq", itemJQ)
	if err != nil {
		return nil, err
	}
	var out []ghItem
	dec := json.NewDecoder(bytes.NewReader(raw))
	for dec.More() {
		var it ghItem
		if err := dec.Decode(&it); err != nil {
			return nil, fmt.Errorf("could not read GitHub's comments: %v", err)
		}
		out = append(out, it)
	}
	return out, nil
}

func fetchComments(ref prurl.Ref) (commentsReply, error) {
	base := fmt.Sprintf("repos/%s/%s", ref.Owner, ref.Repo)
	rep := commentsReply{PR: []prComment{}, Inline: []prComment{}}
	if v, err := ghRun(".", "api", "user", "--jq", ".login"); err == nil {
		rep.Viewer = strings.TrimSpace(string(v))
	}
	conv, err := ghList(fmt.Sprintf("%s/issues/%d/comments", base, ref.Number))
	if err != nil {
		return rep, err
	}
	inl, err := ghList(fmt.Sprintf("%s/pulls/%d/comments", base, ref.Number))
	if err != nil {
		return rep, err
	}
	for _, it := range conv {
		rep.PR = append(rep.PR, prComment{ID: it.ID, Author: it.User, Body: it.Body, CreatedAt: it.CreatedAt, Mine: rep.Viewer != "" && it.User == rep.Viewer})
	}
	for _, it := range inl {
		c := prComment{ID: it.ID, Author: it.User, Body: it.Body, CreatedAt: it.CreatedAt, Path: it.Path, Side: it.Side, InReplyTo: it.InReplyTo, Mine: rep.Viewer != "" && it.User == rep.Viewer}
		switch {
		case it.Line != nil:
			c.Line = *it.Line
			if it.StartLine != nil {
				c.StartLine = *it.StartLine
			}
		case it.OriginalLine != nil: // the line has moved on; keep the comment where it was made
			c.Line = *it.OriginalLine
			if it.OrigStart != nil {
				c.StartLine = *it.OrigStart
			}
		}
		if c.StartLine >= c.Line {
			c.StartLine = 0
		}
		rep.Inline = append(rep.Inline, c)
	}
	return rep, nil
}

type reviewComment struct {
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Side      string `json:"side"`
	Body      string `json:"body"`
	StartLine int    `json:"start_line,omitempty"` // first line of a comment on several lines
	StartSide string `json:"start_side,omitempty"`
}

type reviewRequest struct {
	Event    string          `json:"event"`
	Body     string          `json:"body"`
	Comments []reviewComment `json:"comments"`
}

// clean checks one comment on code and puts it in the shape GitHub wants.
func (c *reviewComment) clean() error {
	c.Body = strings.TrimSpace(c.Body)
	if c.Path == "" || c.Line < 1 || c.Body == "" {
		return errors.New("needs a file, a line and some text")
	}
	if c.Side != "LEFT" {
		c.Side = "RIGHT"
	}
	switch {
	case c.StartLine < 0 || c.StartLine > c.Line:
		return errors.New("starts after the line it ends on")
	case c.StartLine == c.Line:
		c.StartLine = 0
	}
	c.StartSide = ""
	if c.StartLine > 0 {
		c.StartSide = c.Side
	}
	return nil
}

var reviewEvents = map[string]string{"approve": "APPROVE", "changes": "REQUEST_CHANGES", "comment": "COMMENT"}

// validate says what is wrong with a review before GitHub is asked.
func (q *reviewRequest) validate() (string, error) {
	ev, ok := reviewEvents[q.Event]
	if !ok {
		return "", errors.New(`the verdict must be "approve", "changes" or "comment"`)
	}
	q.Body = strings.TrimSpace(q.Body)
	if q.Body == "" && len(q.Comments) == 0 && ev != "APPROVE" {
		return "", errors.New("write a review comment, or add comments to the code, before sending this verdict")
	}
	for i := range q.Comments {
		if err := q.Comments[i].clean(); err != nil {
			return "", fmt.Errorf("comment %d: %v", i+1, err)
		}
	}
	return ev, nil
}

func ghPostJSON(endpoint string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = ghRunIn(b, "api", "--method", "POST", endpoint, "--input", "-")
	return err
}

// handleComments serves GET/POST /api/comments/... for any pull request, or for
// one only when allow says so. Writes need the page the server itself served.
func handleComments(w http.ResponseWriter, r *http.Request, allow func(prurl.Ref) bool) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, commentsPath), "/"), "/")
	if len(parts) != 3 && len(parts) != 4 {
		http.Error(w, "bad comments address", http.StatusBadRequest)
		return
	}
	n, err := strconv.Atoi(parts[2])
	ref, perr := prurl.Parse(fmt.Sprintf("github.com/%s/%s/pull/%d", parts[0], parts[1], n))
	if err != nil || perr != nil || (allow != nil && !allow(ref)) {
		http.Error(w, "bad comments address", http.StatusBadRequest)
		return
	}
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	fail := func(err error) { reply(http.StatusUnprocessableEntity, map[string]string{"error": err.Error()}) }

	if len(parts) == 3 {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rep, err := fetchComments(ref)
		if err != nil {
			fail(err)
			return
		}
		reply(http.StatusOK, rep)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "bad comments address", http.StatusBadRequest)
		return
	}
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	base := fmt.Sprintf("repos/%s/%s", ref.Owner, ref.Repo)
	switch parts[3] {
	case "pr":
		var q struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(body).Decode(&q); err != nil || strings.TrimSpace(q.Body) == "" {
			fail(errors.New("write a comment first"))
			return
		}
		if err := ghPostJSON(fmt.Sprintf("%s/issues/%d/comments", base, ref.Number), map[string]string{"body": strings.TrimSpace(q.Body)}); err != nil {
			fail(err)
			return
		}
		rep, err := fetchComments(ref)
		if err != nil {
			fail(err)
			return
		}
		reply(http.StatusOK, rep)
	case "line":
		// One comment on code, posted at once (GitHub's "Add single comment"), or a reply in a thread.
		var q struct {
			reviewComment
			StartLineCamel int   `json:"startLine"`
			InReplyTo      int64 `json:"inReplyTo"`
		}
		if err := json.NewDecoder(body).Decode(&q); err != nil {
			fail(errors.New("could not read the comment"))
			return
		}
		var payload map[string]any
		if q.InReplyTo > 0 {
			q.Body = strings.TrimSpace(q.Body)
			if q.Body == "" {
				fail(errors.New("write a comment first"))
				return
			}
			payload = map[string]any{"body": q.Body, "in_reply_to": q.InReplyTo}
		} else {
			c := q.reviewComment
			if q.StartLine == 0 {
				c.StartLine = q.StartLineCamel
			}
			if err := c.clean(); err != nil {
				fail(err)
				return
			}
			// GitHub wants the commit the line belongs to: the PR's latest.
			sha, err := ghRun(".", "api", fmt.Sprintf("%s/pulls/%d", base, ref.Number), "--jq", ".head.sha")
			if err != nil {
				fail(err)
				return
			}
			payload = map[string]any{"body": c.Body, "commit_id": strings.TrimSpace(string(sha)), "path": c.Path, "line": c.Line, "side": c.Side}
			if c.StartLine > 0 {
				payload["start_line"], payload["start_side"] = c.StartLine, c.StartSide
			}
		}
		if err := ghPostJSON(fmt.Sprintf("%s/pulls/%d/comments", base, ref.Number), payload); err != nil {
			fail(err)
			return
		}
		rep, err := fetchComments(ref)
		if err != nil {
			fail(err)
			return
		}
		reply(http.StatusOK, rep)
	case "review":
		var q reviewRequest
		if err := json.NewDecoder(body).Decode(&q); err != nil {
			fail(errors.New("could not read the review"))
			return
		}
		ev, err := q.validate()
		if err != nil {
			fail(err)
			return
		}
		payload := map[string]any{"event": ev}
		if q.Body != "" {
			payload["body"] = q.Body
		}
		if len(q.Comments) > 0 {
			payload["comments"] = q.Comments
		}
		if err := ghPostJSON(fmt.Sprintf("%s/pulls/%d/reviews", base, ref.Number), payload); err != nil {
			fail(err)
			return
		}
		rep, err := fetchComments(ref)
		if err != nil {
			fail(err)
			return
		}
		reply(http.StatusOK, rep)
	default:
		http.NotFound(w, r)
	}
}
