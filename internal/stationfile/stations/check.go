// Package stations validates a station file against the spec in
// Docs/StationFileSpec.md.
package stations

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Diffora-dev/diffora/internal/stationfile/glob"
	"github.com/Diffora-dev/diffora/internal/stationfile/yamlparse"
)

// Level is the severity of a problem.
type Level string

const (
	Error   Level = "error"
	Warning Level = "warning"
)

// Problem is one thing wrong with the station file. Line is 0 when it does
// not point at a line of the file.
type Problem struct {
	Level Level
	Code  string
	Line  int
	Msg   string
}

// Station is a part of the system. Outside is true when it owns no files.
type Station struct {
	ID      string
	Name    string
	Group   string // optional zone name; same group = same colored zone
	Files   []string
	Outside bool
	// Packages lists npm packages. On an outside station they stand for that
	// service ("pg" for Postgres), and importing one draws a line to it. On a
	// station with files they are libraries the station is built on (such as
	// winston for logging); they draw no line and just count as claimed.
	Packages []string
	Rules    []Rule
	Line     int
	pats     []*glob.Pattern
}

// Rule is something that must hold for a station. It either says in plain
// words what must hold (Must, judged by a model), or which stations may call it.
type Rule struct {
	ID      string
	Must    string
	Callers []string // station ids; empty means no other station may call
	Block   bool     // break the build, not only report
	Line    int
}

// Edge is a line between two stations.
type Edge struct {
	From, To, Label string
	// Prov says where the line's claim comes from: "code" (proven by the
	// scanner), "asserted" (a person says so, for links the code can't show)
	// or "inferred" (an LLM guessed). Empty means "check it against the code".
	Prov string
	Line int
}

// Result is the outcome of checking one station file.
type Result struct {
	Stations  []Station
	Edges     []Edge
	Hide      []string
	Tests     []string
	NotTests  []string
	Problems  []Problem
	TodoCount int // number of TODO(confirm) marks in the file
	hide      []*glob.Pattern
	tests     []*glob.Pattern
	notTests  []*glob.Pattern
}

func (r Result) IsTest(path string, builtin func(string) bool) bool {
	return !anyMatch(r.notTests, path) && (builtin(path) || anyMatch(r.tests, path))
}

// Errors counts problems with level Error.
func (r Result) Errors() int { return r.count(Error) }

// FirstError is the first problem with level Error. Call it only when Errors is not 0.
func (r Result) FirstError() Problem {
	return r.Problems[0] // finish sorts errors first
}

// Warnings counts problems with level Warning.
func (r Result) Warnings() int { return r.count(Warning) }

func (r Result) Matches(path string) (stations []int, hidden bool) {
	for i, s := range r.Stations {
		if s.ID != "" && anyMatch(s.pats, path) {
			stations = append(stations, i)
		}
	}
	return stations, anyMatch(r.hide, path)
}

func (r Result) Owner(path string) (id string, hidden bool) {
	stations, hidden := r.Matches(path)
	if hidden || len(stations) != 1 {
		return "", hidden
	}
	return r.Stations[stations[0]].ID, false
}

func (r Result) count(l Level) int {
	n := 0
	for _, p := range r.Problems {
		if p.Level == l {
			n++
		}
	}
	return n
}

const (
	maxID    = 40
	maxName  = 28
	maxGroup = 28
	maxLabel = 30
)

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

type checker struct {
	res       Result
	ruleLists []ruleNode
}

// ruleNode is one station's rules list, checked once every station id is known.
type ruleNode struct {
	station int
	n       *yamlparse.Node
}

func (c *checker) add(l Level, code string, line int, format string, args ...any) {
	c.res.Problems = append(c.res.Problems, Problem{Level: l, Code: code, Line: line, Msg: fmt.Sprintf(format, args...)})
}

// Check validates the station file text. When files is not nil it is the list
// of repo-relative paths at the commit being checked, and coverage is checked.
func Check(src string, files []string) Result {
	c := &checker{}
	c.res.TodoCount = strings.Count(src, "TODO(confirm")

	root, errs := yamlparse.Parse(src)
	for _, e := range errs {
		c.add(Error, e.Code, e.Line, "%s", e.Msg)
	}
	if root == nil || hasCode(errs, "bad-yaml") {
		return c.finish()
	}
	if root.Kind != yamlparse.Map {
		c.add(Error, "bad-shape", root.Line, "the file must be a mapping with stations, edges and hide")
		return c.finish()
	}

	c.keys(root, "the file", "stations", "edges", "hide", "tests", "not_tests")

	stations := c.stations(root)
	c.rules(stations)
	c.edges(root, stations)
	c.hide(root)
	if files != nil {
		c.coverage(files)
	}
	c.orphans()
	c.groupSpellings()
	return c.finish()
}

func hasCode(errs []yamlparse.Error, code string) bool {
	for _, e := range errs {
		if e.Code == code {
			return true
		}
	}
	return false
}

func (c *checker) finish() Result {
	sort.SliceStable(c.res.Problems, func(i, j int) bool {
		a, b := c.res.Problems[i], c.res.Problems[j]
		if a.Level != b.Level {
			return a.Level == Error
		}
		return a.Line < b.Line
	})
	return c.res
}

// keys reports keys that are not in the allowed list.
func (c *checker) keys(m *yamlparse.Node, where string, allowed ...string) {
	for _, p := range m.Pairs {
		ok := false
		for _, a := range allowed {
			if p.Key == a {
				ok = true
			}
		}
		if !ok {
			c.add(Error, "unknown-key", p.Line, "unknown key %q in %s (allowed: %s)", p.Key, where, strings.Join(allowed, ", "))
		}
	}
}

// list returns the items of a sequence. An empty value counts as an empty list.
func (c *checker) list(n *yamlparse.Node, what string) []*yamlparse.Node {
	switch {
	case n.Kind == yamlparse.Seq:
		return n.Items
	case n.Kind == yamlparse.Scalar && n.Value == "":
		return nil
	}
	c.add(Error, "bad-shape", n.Line, "%s must be a list", what)
	return nil
}

func (c *checker) scalar(n *yamlparse.Node, what string) (string, bool) {
	if n == nil {
		return "", false
	}
	if n.Kind != yamlparse.Scalar {
		c.add(Error, "bad-shape", n.Line, "%s must be plain text", what)
		return "", false
	}
	return n.Value, true
}

func (c *checker) globs(n *yamlparse.Node, what string) (out []string, pats []*glob.Pattern) {
	for _, it := range c.list(n, what) {
		v, ok := c.scalar(it, what+" entry")
		if !ok {
			continue
		}
		p, err := glob.Compile(v)
		if err != nil {
			c.add(Error, "bad-glob", it.Line, "%s: %q: %s", what, v, err)
			continue
		}
		out, pats = append(out, v), append(pats, p)
	}
	return out, pats
}

func (c *checker) stations(root *yamlparse.Node) map[string]bool {
	ids := map[string]bool{}
	sn := root.Get("stations")
	if sn == nil {
		c.add(Error, "missing-field", 1, "missing required key \"stations\"")
		return ids
	}
	items := c.list(sn, "stations")
	if len(items) == 0 && sn.Kind == yamlparse.Seq || sn.Kind == yamlparse.Scalar && sn.Value == "" {
		c.add(Error, "bad-shape", sn.Line, "stations is empty; a map needs at least one station")
	}
	for _, it := range items {
		if it.Kind != yamlparse.Map {
			c.add(Error, "bad-shape", it.Line, "each station must be a mapping with id, name and optional files")
			continue
		}
		c.keys(it, "a station", "id", "name", "group", "files", "packages", "rules")
		st := Station{Line: it.Line}

		if v, ok := c.scalar(it.Get("id"), "id"); !ok || v == "" {
			if it.Get("id") == nil || ok {
				c.add(Error, "missing-field", it.Line, "station is missing \"id\"")
			}
		} else {
			st.ID = v
			switch {
			case !slugRE.MatchString(v) || len(v) > maxID:
				c.add(Error, "bad-slug", it.Get("id").Line, "id %q must be lowercase letters, digits and \"-\", start with a letter or digit, and be at most %d characters", v, maxID)
			case ids[v]:
				c.add(Error, "duplicate-id", it.Get("id").Line, "id %q is used by more than one station", v)
			}
		}

		if v, ok := c.scalar(it.Get("name"), "name"); !ok || v == "" {
			if it.Get("name") == nil || ok {
				c.add(Error, "missing-field", it.Line, "station %q is missing \"name\"", st.ID)
			}
		} else {
			st.Name = v
			if utf8.RuneCountInString(v) > maxName {
				c.add(Error, "bad-name", it.Get("name").Line, "name %q is longer than %d characters", v, maxName)
			}
		}

		if gn := it.Get("group"); gn != nil {
			if v, ok := c.scalar(gn, "group"); ok {
				switch {
				case strings.TrimSpace(v) == "":
					c.add(Error, "bad-group", gn.Line, "group is empty; omit it for a station with no zone")
				case utf8.RuneCountInString(v) > maxGroup:
					c.add(Error, "bad-group", gn.Line, "group %q is longer than %d characters", v, maxGroup)
				default:
					st.Group = v
					if strings.EqualFold(strings.TrimSpace(v), "Unowned") {
						c.add(Warning, "reserved-group", gn.Line, "group %q matches the reserved Unowned area name; pick another name to avoid confusion", v)
					}
				}
			}
		}

		if fn := it.Get("files"); fn != nil {
			st.Files, st.pats = c.globs(fn, "files")
			if fn.Kind == yamlparse.Seq && len(fn.Items) == 0 || fn.Kind == yamlparse.Scalar && fn.Value == "" {
				c.add(Error, "bad-shape", fn.Line, "station %q has an empty files list; omit files for a station outside the repo", st.ID)
			}
		} else {
			st.Outside = true
		}

		if pn := it.Get("packages"); pn != nil {
			for _, pi := range c.list(pn, "packages") {
				v, ok := c.scalar(pi, "packages entry")
				switch {
				case !ok:
				case v == "" || strings.ContainsAny(v, " \t"):
					c.add(Error, "bad-packages", pi.Line, "packages entry %q must be a package name such as pg or @aws-sdk/client-sqs", v)
				default:
					st.Packages = append(st.Packages, v)
				}
			}
		}

		if rn := it.Get("rules"); rn != nil {
			c.ruleLists = append(c.ruleLists, ruleNode{len(c.res.Stations), rn})
		}

		if st.ID != "" && slugRE.MatchString(st.ID) {
			ids[st.ID] = true
		}
		c.res.Stations = append(c.res.Stations, st)
	}
	return ids
}

func (c *checker) rules(stationIDs map[string]bool) {
	seen := map[string]bool{}
	for _, l := range c.ruleLists {
		for _, it := range c.list(l.n, "rules") {
			if it.Kind != yamlparse.Map {
				c.add(Error, "bad-shape", it.Line, "each rule must be a mapping like {id: only-checkout, callers: [checkout]}")
				continue
			}
			c.keys(it, "a rule", "id", "must", "callers", "mode")
			r := Rule{Line: it.Line}
			if v, ok := c.scalar(it.Get("id"), "id"); !ok || v == "" {
				if it.Get("id") == nil || ok {
					c.add(Error, "missing-field", it.Line, "rule is missing \"id\"")
				}
			} else {
				r.ID = v
				switch {
				case !slugRE.MatchString(v) || len(v) > maxID:
					c.add(Error, "bad-slug", it.Line, "rule id %q must be lowercase letters, digits and \"-\", start with a letter or digit, and be at most %d characters", v, maxID)
				case seen[v]:
					c.add(Error, "duplicate-id", it.Line, "id %q is used by more than one rule", v)
				}
				seen[v] = true
			}
			cn := it.Get("callers")
			if mn := it.Get("must"); mn != nil {
				if v, ok := c.scalar(mn, "must"); ok {
					if r.Must = strings.TrimSpace(v); r.Must == "" {
						c.add(Error, "bad-rule", mn.Line, "rule %q: \"must\" is empty; say in plain words what must hold", r.ID)
					}
				}
				if cn != nil {
					c.add(Error, "bad-rule", it.Line, "rule %q has both \"must\" and \"callers\"; write two rules", r.ID)
				}
			} else if cn == nil {
				c.add(Error, "missing-field", it.Line, "rule %q is missing \"callers\" (use \"callers: []\" for none) or \"must\"", r.ID)
			}
			if cn != nil {
				for _, ci := range c.list(cn, "callers") {
					if v, ok := c.scalar(ci, "callers entry"); ok {
						if !stationIDs[v] {
							c.add(Error, "unresolved-ref", ci.Line, "rule %q names %q, which is not a station", r.ID, v)
						}
						r.Callers = append(r.Callers, v)
					}
				}
			}
			if mn := it.Get("mode"); mn != nil {
				if v, ok := c.scalar(mn, "mode"); ok {
					if v != "report" && v != "block" {
						c.add(Error, "bad-rule", mn.Line, "mode %q must be report or block", v)
					}
					r.Block = v == "block"
				}
			}
			c.res.Stations[l.station].Rules = append(c.res.Stations[l.station].Rules, r)
		}
	}
}

func (c *checker) edges(root *yamlparse.Node, ids map[string]bool) {
	en := root.Get("edges")
	if en == nil {
		c.add(Error, "missing-field", 1, "missing required key \"edges\" (use \"edges: []\" for none)")
		return
	}
	type pair struct{ from, to string }
	seen := map[pair]Edge{}
	for _, it := range c.list(en, "edges") {
		if it.Kind != yamlparse.Map {
			c.add(Error, "bad-edge", it.Line, "each edge must be a mapping like {from: a, to: b, label: text}")
			continue
		}
		c.keys(it, "an edge", "from", "to", "label", "prov")
		e := Edge{Line: it.Line}
		ok := true
		for _, f := range []struct {
			key string
			dst *string
		}{{"from", &e.From}, {"to", &e.To}} {
			v, isScalar := c.scalar(it.Get(f.key), f.key)
			if !isScalar || v == "" {
				if it.Get(f.key) == nil || isScalar {
					c.add(Error, "bad-edge", it.Line, "edge is missing %q", f.key)
				}
				ok = false
				continue
			}
			*f.dst = v
		}
		if ln := it.Get("label"); ln != nil {
			v, isScalar := c.scalar(ln, "label")
			v = strings.TrimSpace(v)
			switch {
			case !isScalar:
				ok = false
			case v == "":
				c.add(Error, "bad-edge", ln.Line, "label is empty; remove it or write a few words")
				ok = false
			case utf8.RuneCountInString(v) > maxLabel:
				c.add(Error, "bad-edge", ln.Line, "label %q is longer than %d characters", v, maxLabel)
				ok = false
			default:
				e.Label = v
			}
		}
		if pn := it.Get("prov"); pn != nil {
			v, isScalar := c.scalar(pn, "prov")
			switch {
			case !isScalar:
				ok = false
			case v == "code" || v == "asserted" || v == "inferred":
				e.Prov = v
			default:
				c.add(Error, "bad-prov", pn.Line, "prov %q must be code, asserted or inferred", v)
				ok = false
			}
		}
		if !ok {
			continue
		}
		for _, end := range []string{e.From, e.To} {
			if !ids[end] {
				c.add(Error, "unresolved-ref", it.Line, "edge names %q, which is not a station", end)
				ok = false
			}
		}
		if !ok {
			continue
		}
		if e.From == e.To {
			c.add(Error, "self-loop", it.Line, "edge from %q to itself", e.From)
			continue
		}
		k := pair{e.From, e.To}
		if prev, dup := seen[k]; dup {
			if prev.Label == e.Label {
				c.add(Warning, "duplicate-edge", it.Line, "edge %s -> %s is written twice (first on line %d); it is merged", e.From, e.To, prev.Line)
			} else {
				c.add(Error, "conflicting-edge", it.Line, "edge %s -> %s appears twice with different labels (line %d); combine them into one label", e.From, e.To, prev.Line)
			}
			continue
		}
		seen[k] = e
		c.res.Edges = append(c.res.Edges, e)
	}
}

func (c *checker) hide(root *yamlparse.Node) {
	if hn := root.Get("hide"); hn != nil {
		c.res.Hide, c.res.hide = c.globs(hn, "hide")
	}
	if tn := root.Get("tests"); tn != nil {
		c.res.Tests, c.res.tests = c.globs(tn, "tests")
	}
	if nn := root.Get("not_tests"); nn != nil {
		c.res.NotTests, c.res.notTests = c.globs(nn, "not_tests")
	}
}

func anyMatch(ps []*glob.Pattern, path string) bool {
	for _, p := range ps {
		if p.Match(path) {
			return true
		}
	}
	return false
}

// coverage checks that every file has exactly one owner: one station or hide.
func (c *checker) coverage(files []string) {
	count := make([]int, len(c.res.Stations))
	for _, f := range files {
		matches, hidden := c.res.Matches(f)
		var claim []string
		for _, i := range matches {
			count[i]++
			claim = append(claim, c.res.Stations[i].ID)
		}
		if hidden {
			claim = append(claim, "hide")
		}
		switch {
		case len(claim) > 1:
			c.add(Error, "double-claimed-file", 0, "%s is claimed by %s", f, strings.Join(claim, ", "))
		case len(claim) == 0:
			c.add(Warning, "unowned-file", 0, "%s", f)
		}
	}
	for i, s := range c.res.Stations {
		if !s.Outside && s.ID != "" && count[i] == 0 {
			c.add(Error, "empty-station", s.Line, "station %q: its files globs match no files", s.ID)
		}
	}
}

func (c *checker) orphans() {
	used := map[string]bool{}
	for _, e := range c.res.Edges {
		used[e.From] = true
		used[e.To] = true
	}
	for _, s := range c.res.Stations {
		if s.ID != "" && !used[s.ID] {
			c.add(Warning, "orphan-station", s.Line, "station %q appears in no edge", s.ID)
		}
	}
}

// groupSpellings warns when two group names differ only by case or spacing,
// which almost always means a typo that would split one zone into two.
func (c *checker) groupSpellings() {
	first := map[string]string{}
	warned := map[string]bool{}
	for _, st := range c.res.Stations {
		if st.Group == "" {
			continue
		}
		key := strings.ToLower(strings.Join(strings.Fields(st.Group), " "))
		prev, ok := first[key]
		if !ok {
			first[key] = st.Group
			continue
		}
		if prev != st.Group && !warned[st.Group] {
			warned[st.Group] = true
			c.add(Warning, "similar-group", st.Line, "group %q differs from %q only by case or spacing; they would be drawn as two zones", st.Group, prev)
		}
	}
}
