package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/route"
)

// interpreters maps the program on a script's first line to a language.
var interpreters = map[string]string{"node": "js", "deno": "js", "bun": "js", "tsx": "js", "ts-node": "js",
	"python": "python", "ruby": "ruby", "php": "php", "perl": "perl", "lua": "lua",
	"sh": "shell", "bash": "shell", "zsh": "shell", "dash": "shell"}

// script is the language of a file that names its interpreter, "?" for one that
// is not known, and "" for any other file.
func script(src []byte) string {
	line, _, _ := bytes.Cut(src, []byte("\n"))
	rest, ok := bytes.CutPrefix(line, []byte("#!"))
	if !ok {
		return ""
	}
	for _, f := range strings.Fields(string(rest)) {
		prog := path.Base(f)
		if prog == "env" || strings.HasPrefix(f, "-") || strings.Contains(f, "=") {
			continue
		}
		if l := interpreters[strings.TrimRight(prog, "0123456789.")]; l != "" {
			return l
		}
		break
	}
	return "?"
}

const maxReplyText = 600 // characters kept of a text the PR or a model wrote

const checkByHand = "Have a person check the file's calls."

// unreadable asks about every changed file that could break a "who may call"
// rule and that the review cannot read.
func (r *Result) unreadable(p *pullRequest) {
	var unknown []string
	for _, c := range p.changes {
		if c.Status != "D" && languages[path.Ext(c.Path)] == "" {
			unknown = append(unknown, c.Path)
		}
	}
	heads, err := repo.ReadFiles(p.dir, p.head, unknown)
	for _, c := range p.changes {
		if c.Status == "D" {
			continue
		}
		if mode := p.is.links[c.Path]; mode != "" {
			if why := p.leadsAstray(c.Path, mode, string(heads[c.Path])); why != "" {
				r.unchecked(p.concerned(c.Path), c.Path, 0, why+", so what is behind it cannot be checked against the rules", "Have a person check what it brings in.")
			}
			continue
		}
		if p.is.sres.IsTest(c.Path, symbols.IsTest) && !p.is.live[c.Path] || strings.HasSuffix(c.Path, ".d.ts") {
			continue
		}
		l := languages[path.Ext(c.Path)]
		if l == "" {
			if l = script(heads[c.Path]); err != nil {
				l = "?"
			}
		}
		var why string
		switch {
		case p.is.ix == nil:
			why = "this build of diffora has no parser"
		case l == "":
			continue
		case !parsers.New().Handles(c.Path):
			why = "diffora has no parser for this file"
		default:
			if f, ok := p.is.ix.File(c.Path); ok && !f.HasError {
				continue
			}
			why = "this file could not be parsed in full"
		}
		var rules []ruleOn
		if l != "" {
			rules = p.is.against(c.Path, strings.TrimSuffix(l, "?"), true)
		}
		for _, t := range p.concerned(c.Path) {
			own := slices.Contains(p.is.owners(c.Path), t.station)
			if own && t.rule.Must == "" && (p.is.ix == nil || p.is.langs[t.station][l]) {
				rules = append(rules, t)
			}
		}
		r.unchecked(rules, c.Path, 0, why+", so calls in it cannot be checked against the rules", checkByHand)
	}
}

// concerned lists the rules that code at file could break, and those on the
// stations that own it.
func (p *pullRequest) concerned(file string) []ruleOn {
	rules := p.is.against(file, "", true)
	for _, s := range p.is.sres.Stations {
		if slices.Contains(p.is.owners(file), s.ID) {
			for _, rule := range s.Rules {
				rules = append(rules, ruleOn{s.ID, rule})
			}
		}
	}
	return rules
}

// leadsAstray says why a symlink or submodule needs a person, or "" when it
// points at files of the repo that no rule is about.
func (p *pullRequest) leadsAstray(file, mode, target string) string {
	if mode == submoduleMode {
		return "this is a submodule, whose code is in another repo"
	}
	to := path.Join(path.Dir(file), target)
	found := false
	for _, f := range p.is.files {
		if !under(f, to) && !under(to, f) {
			continue
		}
		if p.is.links[f] != "" {
			return "this link leads to another link"
		}
		found = true
		for _, s := range p.is.sres.Stations {
			if len(s.Rules) > 0 && slices.Contains(p.is.owners(f), s.ID) {
				return "this link leads to code of station " + s.ID
			}
		}
	}
	if !found {
		return "this link leads out of the repo"
	}
	return ""
}

// movedOut asks when code of a ruled station turns up outside it: from then on
// its rules would not cover it.
func (r *Result) movedOut(p *pullRequest) {
	report := func(from, to, what string) bool {
		var rules []ruleOn
		for _, s := range p.was.sres.Stations {
			if slices.Contains(p.was.owners(from), s.ID) && !slices.Contains(p.was.owners(to), s.ID) {
				for _, rule := range s.Rules {
					rules = append(rules, ruleOn{s.ID, rule})
				}
			}
		}
		if len(rules) > 0 {
			r.askFor(rules, to, 0, what+" moved from "+from+" to "+to+", out of station "+rules[0].station+", so "+names(rules)+" would no longer cover it",
				"Keep the code in the station, or have a person approve the move.")
		}
		return len(rules) > 0
	}
	told := map[string]bool{}
	var olds []string
	for old := range p.moved {
		olds = append(olds, old)
	}
	sort.Strings(olds)
	for _, old := range olds {
		if !p.was.sres.IsTest(old, symbols.IsTest) {
			told[p.moved[old]] = report(old, p.moved[old], "this file")
		}
	}
	if p.is.ix == nil {
		return
	}
	type def struct{ file, name string }
	defs := func(c *code) (out map[string][]lang.Def) {
		out = map[string][]lang.Def{}
		for f := range p.changed {
			if parsed, ok := c.ix.File(f); ok && c.live[f] {
				for _, d := range parsed.Defs {
					if (d.Kind == "function" || d.Kind == "class" || d.Kind == "const-function") && !strings.Contains(d.Name, ".") {
						out[f] = append(out[f], d)
					}
				}
			}
		}
		return out
	}
	was, is := defs(p.was), defs(p.is)
	has := func(defs map[string][]lang.Def, f, name string) bool {
		return slices.ContainsFunc(defs[f], func(d lang.Def) bool { return d.Name == name })
	}
	body := func(rev, f string, d lang.Def) []string {
		src, err := repo.Show(p.dir, rev, f)
		lines := fileLines(src)
		if err != nil || d.EndLine > len(lines) {
			return nil
		}
		return lines[d.StartLine-1 : d.EndLine]
	}
	for _, from := range p.changes {
		if len(p.was.owners(from.Path)) == 0 {
			continue
		}
		for _, d := range was[from.Path] {
			if has(is, from.Path, d.Name) {
				continue
			}
			for _, to := range p.changes {
				if told[to.Path] || !has(is, to.Path, d.Name) || has(was, to.Path, d.Name) {
					continue
				}
				i := slices.IndexFunc(is[to.Path], func(n lang.Def) bool { return n.Name == d.Name })
				if alike(body(p.fork, from.Path, d), body(p.head, to.Path, is[to.Path][i])) && report(from.Path, to.Path, d.Name) {
					break
				}
			}
		}
	}
}

// alike reports whether at least half of a's lines are in b.
func alike(a, b []string) bool {
	in := map[string]bool{}
	for _, l := range b {
		in[strings.TrimSpace(l)] = true
	}
	all, same := 0, 0
	for _, l := range a {
		if l = strings.TrimSpace(l); len(l) > 3 {
			all++
			if in[l] {
				same++
			}
		}
	}
	return all > 0 && 2*same >= all
}

// resolution asks when the PR changes what TypeScript imports resolve to, in the
// parts of the config that the tracer does not follow in full.
func (r *Result) resolution(p *pullRequest) {
	for _, c := range p.changes {
		if path.Ext(c.Path) != ".json" || p.is.ix == nil {
			continue
		}
		old, _ := repo.Show(p.dir, p.fork, c.Path) // "" for a file the PR adds
		now, _ := repo.Show(p.dir, p.head, c.Path)
		a, b := mapping(c.Path, old), mapping(c.Path, now)
		if a == b {
			continue
		}
		var rules []ruleOn
		for _, s := range p.is.sres.Stations {
			for _, rule := range s.Rules {
				if rule.Must == "" && (s.Outside || p.is.langs[s.ID]["js"]) {
					rules = append(rules, ruleOn{s.ID, rule})
				}
			}
		}
		r.unchecked(rules, c.Path, 0, "this PR changes what imports resolve to, from "+clip(a)+" to "+clip(b)+", so an import may now lead somewhere the review does not see",
			"Have a person check that no import now leads to a station its file may not call.")
	}
}

// mapping is the part of a package.json or a tsconfig that maps import names to
// files, as text.
func mapping(file string, src []byte) string {
	var top map[string]json.RawMessage
	if json.Unmarshal(symbols.StripJSONC(src), &top) != nil {
		if len(src) > 0 && strings.HasPrefix(path.Base(file), "tsconfig") {
			return "a file that cannot be read"
		}
		return "nothing"
	}
	keep := map[string]json.RawMessage{}
	if path.Base(file) == "package.json" {
		for _, k := range []string{"imports", "browser"} {
			keep[k] = top[k]
		}
		for _, k := range []string{"main", "module", "types", "exports"} {
			if bytes.Contains(top[k], []byte("..")) {
				keep[k] = top[k]
			}
		}
	} else {
		var opts map[string]json.RawMessage
		_ = json.Unmarshal(top["compilerOptions"], &opts)
		for _, k := range []string{"baseUrl", "paths", "rootDirs", "moduleSuffixes"} {
			keep[k] = opts[k]
		}
		// One relative parent is followed. A list or a package is not.
		// Other tools' files say "extends" too, and decide no imports.
		base := path.Base(file)
		ts := strings.HasPrefix(base, "tsconfig") || strings.HasPrefix(base, "jsconfig") || opts != nil
		if e := string(top["extends"]); ts && (strings.HasPrefix(e, "[") || strings.HasPrefix(e, `"`) && !strings.HasPrefix(e, `".`) && !strings.HasPrefix(e, `"@tsconfig/`)) {
			keep["extends"] = top["extends"]
		}
	}
	for k, v := range keep {
		if len(v) == 0 {
			delete(keep, k)
		}
	}
	if len(keep) == 0 {
		return "nothing"
	}
	return oneLine(text(keep))
}

func fileLines(body []byte) []string {
	if len(body) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
}

func text(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// oneLine is s on one line with nothing unprintable, so that text from a model
// or a finding cannot leave the comment or the quotes it is printed in.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.Join(strings.Fields(s), " "))
}

func clip(s string) string { return route.Clip(strings.TrimSpace(s), maxReplyText) }
