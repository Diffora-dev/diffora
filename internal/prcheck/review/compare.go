package review

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

// compare adds a finding for each forbidden call at the head: a block when the
// PR adds it, a comment when the base had it, and an ask when that cannot be told.
func (r *Result) compare(p *pullRequest) {
	wasCalls, wasDoubts := p.was.forbidden()
	calls, doubts := p.is.forbidden()
	at := func(old string) string { // where an old file is now
		if to, ok := p.moved[old]; ok {
			return to
		}
		return old
	}
	lines := oldLines{p: p, from: map[string]string{}, hunks: map[string][]hunk{}}
	for old, now := range p.moved {
		lines.from[now] = old
	}

	used := make([]bool, len(wasCalls))
	match := func(same func(b call) bool) bool {
		i := slices.IndexFunc(wasCalls, func(b call) bool { return !used[b.index] && same(b) })
		if i >= 0 {
			used[i] = true
		}
		return i >= 0
	}
	for i := range wasCalls {
		wasCalls[i].index = i
	}
	defines := func(c *code, file, name string) bool {
		f, ok := c.ix.File(file)
		return ok && slices.ContainsFunc(f.Defs, func(d lang.Def) bool { return d.Name == name })
	}
	// The same call: first by line, then a line edited inside the same function. A
	// function with a new name is the same one if neither name was on both sides.
	old := make([]bool, len(calls))
	for i, c := range calls {
		n := lines.at(c.file, c.line)
		old[i] = n > 0 && match(func(b call) bool {
			return b.line == n && at(b.file) == c.file && b.like(c) && b.kind == c.kind && (at(b.to) == c.to || !p.changed[c.file]) &&
				(b.in == c.in || !defines(p.is, c.file, b.in) && !defines(p.was, b.file, c.in))
		})
	}
	for i, c := range calls {
		old[i] = old[i] || (c.in != "" || c.kind == imported) && match(func(b call) bool {
			return at(b.file) == c.file && b.like(c) && b.kind == c.kind && b.in == c.in && at(b.to) == c.to
		})
	}

	// The old call under a new name, which the PR gives to what it calls.
	renamed := make([]bool, len(calls))
	for i, c := range calls {
		oldTo := c.to
		if from, ok := lines.from[c.to]; ok {
			oldTo = from
		}
		renamed[i] = !old[i] && defines(p.is, c.to, c.symbol) && !defines(p.was, oldTo, c.symbol) && match(func(b call) bool {
			return at(b.file) == c.file && b.rule.ID == c.rule.ID && b.kind == c.kind &&
				defines(p.was, b.to, b.symbol) && !defines(p.is, at(b.to), b.symbol)
		})
	}

	type key struct{ rule, file, to, symbol string }
	at1 := map[key]int{}
	rank := map[string]int{Comment: 1, Ask: 2, Block: 3}
	for i, c := range calls {
		if c.covered {
			continue
		}
		f := c.finding()
		switch {
		case old[i] && c.blind && p.changed[c.file]:
			f.Result = Ask
			f.Proof += " The base branch had this too, but which of its code the file uses cannot be seen, and the PR changes the file."
		case old[i]:
			if !p.changed[c.file] && !p.changed[c.to] {
				continue
			}
			f.Result = Comment
			f.Proof += " This was already on the base branch."
		case renamed[i]:
			f.Result = Ask
			f.Proof += " The base branch had a call here to a name the PR takes away, so what it calls may only have a new name."
		case len(c.from) == 0 && lines.from[c.file] != "" && len(p.was.owners(lines.from[c.file])) > 0 && lines.at(c.file, c.line) > 0:
			f.Result = Ask
			f.Proof += " The line is not new: the PR moved its file out of station " + strings.Join(p.was.owners(lines.from[c.file]), ", ") + "."
		case slices.ContainsFunc(wasCalls, func(b call) bool {
			if c.kind == imported {
				return b.kind == imported && b.rule.ID == c.rule.ID && p.changed[b.file]
			}
			return !used[b.index] && b.like(c) && !(b.kind == mentioned && c.kind == called)
		}):
			f.Result = Ask
			f.Proof += " The PR also takes such a call away, so it may only have moved."
		}
		k := key{c.rule.ID, c.file, c.to, c.symbol}
		if j, ok := at1[k]; !ok {
			at1[k] = len(r.Findings)
			r.Findings = append(r.Findings, f)
		} else if rank[f.Result] > rank[r.Findings[j].Result] {
			r.Findings[j] = f
		}
	}

	known := map[[2]string]int{}
	for _, d := range wasDoubts {
		known[[2]string{at(d.file), d.what}]++
	}
	for _, d := range doubts {
		k := [2]string{d.file, d.what}
		if known[k]--; known[k] >= 0 {
			continue
		}
		r.unchecked(d.rules, d.file, d.line, fmt.Sprintf("%s uses %s, which cannot be followed: %s. It may break %s.", d.file, d.what, d.why, names(d.rules)),
			"Import the code directly, or have a person check where this leads.")
	}
}

func names(rules []ruleOn) string {
	var ids []string
	for _, t := range rules {
		ids = append(ids, t.rule.ID)
	}
	if len(ids) == 1 {
		return "rule " + ids[0]
	}
	return "rules " + strings.Join(ids, ", ")
}

// like reports whether two calls break the same rule with the same name.
func (c call) like(o call) bool { return c.rule.ID == o.rule.ID && c.symbol == o.symbol }

func (c call) finding() Finding {
	f := ruleOn{c.station, c.rule}.finding(Block, c.file, c.line, "", "Remove the call.")
	f.ID = id(c.rule.ID, c.file, c.to, c.symbol)
	what := "imports " + c.to
	switch c.symbol {
	case "":
	case "*": // the whole module, as a Go package or a namespace import is named
		what = "uses " + c.to
	default:
		what = "uses " + c.symbol + " from " + c.to
	}
	from := "a file no station owns"
	if len(c.from) > 0 {
		from = "station " + strings.Join(c.from, ", ")
	}
	allowed := "no other station"
	if len(c.rule.Callers) > 0 {
		allowed = "only " + strings.Join(c.rule.Callers, ", ")
		f.Clears = "Remove the call, or make it from " + strings.Join(c.rule.Callers, " or ") + "."
	}
	f.Proof = fmt.Sprintf("%s:%d (%s) %s. Rule %s lets %s call %s.", c.file, c.line, from, what, c.rule.ID, allowed, c.station)
	return f
}

// oldLines maps a line at the head to the line it was before the PR.
type oldLines struct {
	p     *pullRequest
	from  map[string]string // new path to old path
	hunks map[string][]hunk
}

type hunk struct{ oldStart, oldLen, newStart, newLen int }

// at is 0 for a line the PR added or changed.
func (o oldLines) at(file string, line int) int {
	if !o.p.changed[file] {
		return line
	}
	hs, ok := o.hunks[file]
	if !ok {
		old := file
		if from, renamed := o.from[file]; renamed {
			old = from
		}
		// Two blobs, so that no file name or line of the PR can pass for a header.
		// It fails for a file the PR adds, and then every line is new.
		out, err := repo.Git(o.p.dir, "diff", "-U0", "--text", "--no-color", "--no-ext-diff", "--no-textconv", o.p.fork+":"+old, o.p.head+":"+file)
		if err != nil {
			hs = []hunk{{newStart: 1, newLen: 1 << 30}}
		} else {
			hs = readHunks(string(out))
		}
		o.hunks[file] = hs
	}
	shift := 0
	for _, h := range hs {
		if h.newLen > 0 && line >= h.newStart && line < h.newStart+h.newLen {
			return 0
		}
		if h.newLen > 0 && line < h.newStart || h.newLen == 0 && line <= h.newStart {
			break
		}
		shift += h.oldLen - h.newLen
	}
	return line + shift
}

var hunkStart = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

func readHunks(diff string) []hunk {
	var hs []hunk
	for _, line := range strings.Split(diff, "\n") {
		m := hunkStart.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		n := func(s string) int {
			if s == "" {
				return 1
			}
			v, _ := strconv.Atoi(s)
			return v
		}
		hs = append(hs, hunk{n(m[1]), n(m[2]), n(m[3]), n(m[4])})
	}
	return hs
}
