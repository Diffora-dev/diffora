// Package tour saves the LLM's review (route, summary, risks, decisions,
// recommendation) as a YAML file the author can edit, and reads it back.
// A file belongs to one head commit: .diffora/reviews/<sha>.yaml. When it is
// there, it is what the page shows.
package tour

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Diffora-dev/diffora/internal/ai/story"
	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
	"github.com/Diffora-dev/diffora/internal/stationfile/yamlsubset"
)

// Dir is where review files live, relative to the repo.
const Dir = ".diffora/reviews"

// Path is the review file for a head commit.
func Path(dir, sha string) string { return filepath.Join(dir, Dir, sha+".yaml") }

func At(dir, rev string) (sha, path, rel string, err error) {
	out, err := repo.Git(dir, "rev-parse", rev)
	if err != nil {
		return "", "", "", err
	}
	sha = strings.TrimSpace(string(out))
	if len(sha) > 12 {
		sha = sha[:12]
	}
	return sha, Path(dir, sha), filepath.ToSlash(filepath.Join(Dir, sha+".yaml")), nil
}

// Loaded is a review file read back and checked against the real change.
type Loaded struct {
	Head   string
	Result story.Result
	Edited bool
}

// Write saves res for the head commit. It never replaces a file that
// is already there, since that file may hold the author's edits.
func Write(path, head, base string, res story.Result) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body := render(head, base, res)
	return os.WriteFile(path, []byte(body+"hash: "+q(digest(body))+"\n"), 0o644)
}

// Save writes the review file, replacing whatever is there. It is for the
// author's own edits (made in the page), so unlike Write it does not refuse an
// existing file.
func Save(path, head, base string, res story.Result) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(render(head, base, res)), 0o644)
}

func digest(text string) string {
	h := sha256.New()
	for _, line := range strings.SplitAfter(text, "\n") {
		if !strings.HasPrefix(line, "hash: ") {
			h.Write([]byte(line))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func q(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}

func render(head, base string, res story.Result) string {
	var b strings.Builder
	b.WriteString("# Diffora review file for this commit. Edit anything below; the page shows it as written and marks it as edited.\n")
	fmt.Fprintf(&b, "head: %s\nbase: %s\n", q(head), q(base))
	rv := res.Review
	if rv != nil {
		if rv.By != "" {
			fmt.Fprintf(&b, "written_by: %s\n", q(rv.By))
		}
		if rv.Summary != "" {
			fmt.Fprintf(&b, "summary: %s\n", q(rv.Summary))
		}
		if len(rv.KeyChanges) > 0 {
			b.WriteString("keyChanges:\n")
			for _, k := range rv.KeyChanges {
				fmt.Fprintf(&b, "  - %s\n", q(k))
			}
		}
	}
	b.WriteString("stops:\n")
	for _, s := range res.Stories {
		fmt.Fprintf(&b, "  - title: %s\n    why: %s\n    files:\n", q(s.Title), q(s.Why))
		for _, f := range s.Files {
			fmt.Fprintf(&b, "      - %s\n", q(f))
		}
	}
	if rv == nil {
		return b.String()
	}
	if len(rv.Decisions) > 0 {
		b.WriteString("decisions:\n")
		for _, d := range rv.Decisions {
			fmt.Fprintf(&b, "  - question: %s\n    context: %s\n    at: %s\n    source: %s\n", q(d.Question), q(d.Context), q(d.At), q(d.Source))
		}
	}
	if len(rv.Risks) > 0 {
		b.WriteString("risks:\n")
		for _, r := range rv.Risks {
			fmt.Fprintf(&b, "  - title: %s\n    text: %s\n    at: %s\n    source: %s\n", q(r.Title), q(r.Text), q(r.At), q(r.Source))
		}
	}
	if r := rv.Recommendation; r != nil {
		fmt.Fprintf(&b, "recommendation:\n  verdict: %s\n  reason: %s\n  source: %s\n", q(r.Verdict), q(r.Reason), q(r.Source))
	}
	return b.String()
}

// Read loads a review file and checks it against rep the same way an LLM reply
// is checked: files that the PR did not change and pins that do not exist are
// dropped. The file needs at least one usable stop.
func Read(path string, rep match.Report) (Loaded, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Loaded{}, err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	root, errs := yamlsubset.Parse(text)
	if len(errs) > 0 {
		return Loaded{}, fmt.Errorf("%s: %s", filepath.Base(path), errs[0])
	}
	if root == nil || root.Kind != yamlsubset.Map {
		return Loaded{}, errors.New("the review file is not a mapping")
	}
	raw, err := json.Marshal(toAny(root))
	if err != nil {
		return Loaded{}, err
	}
	// The file says "stops"; the checker reads "stories".
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	m["stories"] = m["stops"]
	raw, _ = json.Marshal(m)
	var l Loaded // a `status:` line in an older file is ignored
	l.Head = str(m["head"])
	l.Edited = str(m["hash"]) != digest(text)
	if l.Result.Stories, err = story.Parse(string(raw), rep); err != nil {
		return Loaded{}, err
	}
	if l.Result.Review = story.ParseReview(string(raw), rep); l.Result.Review != nil {
		l.Result.Review.By = str(m["written_by"])
	}
	return l, nil
}

func str(v any) string { s, _ := v.(string); return s }

func toAny(n *yamlsubset.Node) any {
	switch n.Kind {
	case yamlsubset.Map:
		m := map[string]any{}
		for _, p := range n.Pairs {
			m[p.Key] = toAny(p.Val)
		}
		return m
	case yamlsubset.Seq:
		out := make([]any, 0, len(n.Items))
		for _, it := range n.Items {
			out = append(out, toAny(it))
		}
		return out
	}
	return n.Value
}

// Others lists the head commits that have a review file in dir, so a stale
// tour can be told apart from a missing one.
func Others(dir string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, Dir, "*.yaml"))
	var out []string
	for _, f := range m {
		out = append(out, strings.TrimSuffix(filepath.Base(f), ".yaml"))
	}
	return out
}
