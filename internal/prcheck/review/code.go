package review

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Diffora-dev/diffora/internal/codeanalysis/scan"
	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// languages groups the extensions of code whose files can call each other.
var languages = map[string]string{}

func init() {
	for name, exts := range map[string]string{
		"js": "js jsx mjs cjs ts tsx mts cts vue svelte astro", "python": "py pyw ipynb", "jvm": "java kt kts scala groovy clj",
		"go": "go s", "native": "c h cc cpp hpp m mm swift", "dotnet": "cs fs vb", "ruby": "rb", "php": "php",
		"rust": "rs", "elixir": "ex exs", "shell": "sh bash", "dart": "dart", "lua": "lua", "perl": "pl pm",
	} {
		for _, e := range strings.Fields(exts) {
			languages["."+e] = name
		}
	}
}

// code is the repo at one commit, as the review reads it.
type code struct {
	sres     stations.Result
	ix       *symbols.Index
	files    []string
	links    map[string]string          // symlinks and submodules, with their git mode
	live     map[string]bool            // files that run in production: all but tests, and any test those import
	langs    map[string]map[string]bool // the languages of each station's files
	packages map[string]map[string]string
	gomods   []gomod
	found    map[string][]string // named's answers
}

// gomod is what a go.mod says about import paths the tracer may misread.
type gomod struct {
	dir, module string
	requires    []string
	replaces    map[string]string
}

func readCode(dir, rev string, sres stations.Result) (*code, error) {
	c := &code{sres: sres, links: map[string]string{}, langs: map[string]map[string]bool{},
		packages: map[string]map[string]string{}, found: map[string][]string{}}
	tree, err := repo.Git(dir, "ls-tree", "-r", "-z", rev)
	if err != nil {
		return nil, err
	}
	var manifests []string
	for _, e := range strings.Split(string(tree), "\x00") {
		meta, p, ok := strings.Cut(e, "\t")
		if !ok {
			continue
		}
		c.files = append(c.files, p)
		if mode, _, _ := strings.Cut(meta, " "); mode == linkMode || mode == submoduleMode {
			c.links[p] = mode
		}
		for _, id := range c.owners(p) {
			if c.langs[id] == nil {
				c.langs[id] = map[string]bool{}
			}
			c.langs[id][languages[path.Ext(p)]] = true
		}
		if b := path.Base(p); b == "package.json" || b == "go.mod" {
			manifests = append(manifests, p)
		}
	}
	if parsers.New == nil {
		return c, nil
	}
	sc, err := scan.RunAt(dir, rev, sres, parsers.New())
	if err != nil {
		return nil, err
	}
	c.ix = sc.Index
	blobs, err := repo.ReadFiles(dir, rev, manifests)
	if err != nil {
		return nil, err
	}
	for _, m := range manifests {
		if path.Base(m) == "go.mod" {
			c.gomods = append(c.gomods, readGomod(path.Dir(m), blobs[m]))
			continue
		}
		c.packages[path.Dir(m)] = dependencies(blobs[m])
	}
	c.findLive()
	return c, nil
}

const (
	linkMode      = "120000"
	submoduleMode = "160000"
)

// owners lists the stations whose files include p, hidden or not.
func (c *code) owners(p string) []string {
	var ids []string
	hits, _ := c.sres.Matches(p)
	for _, i := range hits {
		ids = append(ids, c.sres.Stations[i].ID)
	}
	return ids
}

func dependencies(src []byte) map[string]string {
	var pj map[string]json.RawMessage
	_ = json.Unmarshal(src, &pj)
	deps := map[string]string{}
	for _, k := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
		var m map[string]string
		_ = json.Unmarshal(pj[k], &m)
		for name, v := range m {
			if deps[name] == "" || k == "dependencies" {
				deps[name] = v
			}
		}
	}
	return deps
}

var moduleLine = regexp.MustCompile("(?m)^\\s*module\\s*\\(?\\s*[\"`]?([^\\s\"`)]+)")

func readGomod(dir string, src []byte) gomod {
	text := regexp.MustCompile(`//.*`).ReplaceAllString(string(src), "")
	g := gomod{dir: dir, replaces: map[string]string{}}
	if m := moduleLine.FindStringSubmatch(text); m != nil {
		g.module = m[1]
	}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) > 0 && (f[0] == "require" || f[0] == "replace") {
			f = f[1:]
		}
		if len(f) == 0 {
			continue
		}
		name := strings.Trim(f[0], "\"`")
		if i := slices.Index(f, "=>"); i > 0 && i+1 < len(f) {
			g.replaces[name] = strings.Trim(f[i+1], "\"`")
		} else {
			g.requires = append(g.requires, name)
		}
	}
	return g
}

// reference is one way a file names another module: an import, a re-export or
// code loaded by name.
type reference struct {
	lang.Import
	name  string // the one name a re-export passes on, or ""
	blind bool   // what the file uses of the module is not seen
}

// references lists what p names, without what is only there for types.
func (c *code) references(p string) []reference {
	f, ok := c.ix.File(p)
	if !ok {
		return nil
	}
	js := languages[path.Ext(p)] == "js"
	var out []reference
	add := func(im lang.Import, name string, blind bool) {
		if js {
			im.Module, _, _ = strings.Cut(im.Module, "?") // "./logo.svg?raw"
		}
		if im.Module != "" && !im.TypeOnly {
			out = append(out, reference{im, name, blind})
		}
	}
	for _, im := range f.Imports {
		add(im, "", len(im.Specs) == 0)
	}
	if js { // in Python every import is an export too
		for _, e := range f.Exports {
			name := e.Original
			if name == "*" {
				name = ""
			}
			add(lang.Import{Module: e.Module, Line: e.Line, TypeOnly: e.TypeOnly}, name, false)
		}
	}
	for _, l := range f.Loads {
		im := lang.Import{Module: l.Module, Line: l.Line}
		if path.Ext(p) == ".java" && len(c.ix.Targets(p, im)) == 0 {
			continue // a dotted name that is no class of this repo
		}
		add(im, "", true)
	}
	return out
}

// devOnly matches files that are not tests but that only test and story tools load.
var devOnly = regexp.MustCompile(`(^|/)(vitest|jest|playwright|cypress)\.[^/]+$|\.(stories|story)\.[^/.]+$`)

// findLive marks every file but tests, then the tests those files import: a
// test's name must not hide code that production uses.
func (c *code) findLive() {
	c.live = map[string]bool{}
	var todo []string
	mark := func(p string) {
		if !c.live[p] {
			c.live[p] = true
			todo = append(todo, p)
		}
	}
	for _, p := range c.files {
		if !c.ix.IsTest(p) && !devOnly.MatchString(p) {
			mark(p)
		}
	}
	for len(todo) > 0 {
		p := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, ref := range c.references(p) {
			targets := c.ix.Targets(p, ref.Import)
			if len(targets) > 1 && (path.Ext(p) == ".java" || path.Ext(p) == ".cs") {
				continue // namespace imports reach only the classes the code names, found below
			}
			for _, to := range targets {
				mark(to)
			}
		}
		if path.Ext(p) == ".java" || path.Ext(p) == ".cs" { // same-package or namespace calls need no import
			for _, u := range c.ix.ResolveCalls(p) {
				if u.Found {
					mark(u.To)
				}
			}
		}
	}
	for _, p := range c.files { // last, so that the tests these import stay tests
		c.live[p] = c.live[p] || !c.ix.IsTest(p)
	}
}

// packageFor finds the dependency a package.json at or above p lists for spec.
// some is false when there is no package.json to look in.
func (c *code) packageFor(p, spec string) (name, version string, some bool) {
	parts := strings.SplitN(spec, "/", 3)
	name = parts[0]
	if strings.HasPrefix(name, "@") && len(parts) > 1 {
		name += "/" + parts[1]
	}
	for d := path.Dir(p); ; d = path.Dir(d) {
		if deps, ok := c.packages[d]; ok {
			some = true
			for _, n := range []string{name, "@types/" + strings.ReplaceAll(strings.TrimPrefix(name, "@"), "/", "__")} {
				if v, ok := deps[n]; ok {
					return name, v, true
				}
			}
		}
		if d == "." {
			return name, "", some
		}
	}
}

func under(spec, root string) bool { return spec == root || strings.HasPrefix(spec, root+"/") }

// outside lists the outside stations a module specifier stands for. sure is
// false when something in the repo has taken the package's name.
func (c *code) outside(p, spec string) (ids []string, sure bool) {
	if strings.HasPrefix(spec, ".") {
		return nil, true
	}
	specs := []string{spec}
	js := languages[path.Ext(p)] == "js"
	if js {
		name, v, _ := c.packageFor(p, spec)
		if real, ok := strings.CutPrefix(v, "npm:"); ok {
			if i := strings.LastIndex(real, "@"); i > 0 {
				real = real[:i]
			}
			specs = append(specs, real+strings.TrimPrefix(spec, name))
		}
	}
	if path.Ext(p) == ".go" {
		for _, g := range c.gomods {
			for from, to := range g.replaces {
				if under(spec, from) {
					specs = append(specs, to+strings.TrimPrefix(spec, from))
				}
			}
		}
	}
	_, kind := c.ix.ResolveModule(p, spec)
	for _, s := range specs {
		if kind == symbols.External {
			ids = append(ids, scan.OutsideFor(c.sres.Stations, p, s)...)
		}
		builtin := js && scan.NodeBuiltin(s)
		if kind == symbols.External && !builtin {
			continue
		}
		for _, st := range c.sres.Stations {
			if st.Outside && slices.ContainsFunc(st.Packages, func(e string) bool {
				return under(strings.TrimPrefix(s, "node:"), strings.TrimPrefix(e, "node:"))
			}) {
				ids = append(ids, st.ID)
			}
		}
	}
	return set(ids), kind == symbols.External
}

// platform holds modules that come with a runtime and that scan does not list.
var platform = map[string]bool{"async_hooks": true, "constants": true, "diagnostics_channel": true, "domain": true,
	"inspector": true, "punycode": true, "repl": true, "sys": true, "trace_events": true, "wasi": true, "dgram": true,
	"bun": true, "vscode": true}

// lost says why the tracer cannot tell where spec leads, or "". named holds the
// repo files that its last words name, if there are any.
func (c *code) lost(p, spec string) (why string, named []string) {
	_, kind := c.ix.ResolveModule(p, spec)
	if kind == symbols.Internal {
		return "", nil
	}
	first, _, _ := strings.Cut(strings.NewReplacer(".", "/").Replace(strings.TrimLeft(spec, "./")), "/")
	for l := range c.links {
		if first != "" && path.Base(l) == first {
			return "it goes through a link or a submodule", nil
		}
	}
	const noFile = "it points into the repo, but no file there matches"
	if kind == symbols.Unresolved {
		return noFile, nil
	}
	const unlisted = "no manifest lists it as a dependency"
	switch languages[path.Ext(p)] {
	case "js":
		scheme, _, _ := strings.Cut(spec, ":")
		if platform[strings.SplitN(spec, "/", 2)[0]] || scan.NodeBuiltin(spec) || scheme != spec && slices.Contains([]string{"bun", "cloudflare", "astro"}, scheme) {
			return "", nil
		}
		if strings.Contains(spec, "://") {
			return "it is loaded from a URL", nil
		}
		_, v, some := c.packageFor(p, spec)
		if v != "" && !strings.HasPrefix(v, "link:") && !strings.HasPrefix(v, "file:") && !strings.HasPrefix(v, "portal:") {
			return "", nil
		}
		if named = c.named(strings.TrimLeft(spec, "@~#/")); len(named) > 0 || some || strings.ContainsAny(spec[:1], "#~/") || strings.HasPrefix(spec, "@/") {
			return unlisted, named
		}
	case "python":
		if strings.Contains(spec, ".") {
			if named = c.named(strings.ReplaceAll(spec, ".", "/")); len(named) > 0 {
				return "a file of this repo has that name", named
			}
		}
	case "go":
		listed := !strings.Contains(strings.SplitN(spec, "/", 2)[0], ".") || len(c.gomods) == 0
		for _, g := range c.gomods {
			if under(spec, g.module) {
				return noFile, nil
			}
			for from, to := range g.replaces {
				if under(spec, from) && strings.HasPrefix(to, ".") {
					return "go.mod replaces it with a folder", nil
				}
			}
			listed = listed || slices.ContainsFunc(g.requires, func(r string) bool { return under(spec, r) })
		}
		if !listed {
			return unlisted, nil
		}
	}
	return "", nil
}

// named lists the code files whose path ends in words, or in all but its first.
func (c *code) named(words string) []string {
	if hits, ok := c.found[words]; ok {
		return hits
	}
	ends := []string{"/" + words}
	if _, rest, ok := strings.Cut(words, "/"); ok {
		ends = append(ends, "/"+rest)
	}
	var hits []string
	for _, f := range c.files {
		if languages[path.Ext(f)] == "" {
			continue
		}
		f0 := "/" + strings.TrimSuffix(f, path.Ext(f))
		for _, end := range ends {
			end = strings.TrimSuffix(end, path.Ext(end))
			if strings.HasSuffix(f0, end) || strings.HasSuffix(f0, end+"/index") || strings.HasSuffix(f0, end+"/__init__") {
				hits = append(hits, f)
				break
			}
		}
	}
	c.found[words] = hits
	return hits
}

// ruleOn is a rule with the station it is on.
type ruleOn struct {
	station string
	rule    stations.Rule
}

func (t ruleOn) finding(result, file string, line int, proof, clears string) Finding {
	f := Finding{ID: id(t.rule.ID, file), Result: result, Rule: t.rule.ID, Mode: "report", Station: t.station, File: file, Line: line, Proof: proof, Clears: clears}
	if t.rule.Block {
		f.Mode = "block"
	}
	return f
}

// allowed reports whether a file of the stations in from may call station.
func allowed(rule stations.Rule, station string, from []string) bool {
	return len(from) > 0 && !slices.ContainsFunc(from, func(f string) bool { return f != station && !slices.Contains(rule.Callers, f) })
}

// against lists the "who may call" rules that code in p, written in language l,
// could break. l is "" when any language will do. outside adds the rules on
// outside stations.
func (c *code) against(p, l string, outside bool) []ruleOn {
	from := c.owners(p)
	outside = outside && l != "shell" // a shell script has no way to import a package
	var out []ruleOn
	for _, s := range c.sres.Stations {
		if s.Outside && !outside || !s.Outside && l != "" && !c.langs[s.ID][l] {
			continue
		}
		for _, rule := range s.Rules {
			if rule.Must == "" && !allowed(rule, s.ID, from) {
				out = append(out, ruleOn{s.ID, rule})
			}
		}
	}
	return out
}

// call is one use of a ruled station from a place its rule does not allow.
type call struct {
	rule    stations.Rule
	station string   // the station the rule is on
	from    []string // the stations owning the calling file
	file    string
	line    int
	to      string // the file called, or the package imported from an outside station
	symbol  string // "" for an import
	in      string // the definition the call is in
	kind    kind
	blind   bool // an import whose uses are not seen
	covered bool // an import whose uses are listed as calls of their own
	index   int  // its place among the calls of the base
}

type kind int

const (
	called kind = iota
	mentioned
	imported
)

// doubt is a place that may break the rules, where the tracer cannot follow.
type doubt struct {
	rules []ruleOn
	file  string
	line  int
	what  string // the code in question
	why   string
}

// declares reports whether p is a declaration file with no code of its own beside it.
func (c *code) declares(p string) bool {
	stem, ok := strings.CutSuffix(p, ".d.ts")
	return ok && !slices.ContainsFunc(c.files, func(f string) bool {
		ext, beside := strings.CutPrefix(f, stem)
		return beside && languages[ext] == "js"
	})
}

// erased reports whether everything called name in file p is a type that is
// gone at run time.
func (c *code) erased(p, name string) bool {
	if c.declares(p) {
		return true
	}
	f, ok := c.ix.File(p)
	if !ok {
		return false
	}
	some := false
	for _, d := range f.Defs {
		if d.Name == name {
			if !d.Erased {
				return false
			}
			some = true
		}
	}
	return some
}

// forbidden lists the calls that break a "who may call" rule, in file order, and
// the places where that cannot be told. A file no station owns, hidden or not,
// is not an allowed caller.
func (c *code) forbidden() (calls []call, doubts []doubt) {
	byID := map[string]stations.Station{}
	for _, s := range c.sres.Stations {
		byID[s.ID] = s
	}
	paths := c.ix.Paths()
	sort.Strings(paths)
	for _, p := range paths {
		if !c.live[p] || c.links[p] != "" {
			continue
		}
		from := c.owners(p)
		add := func(station string, u call) (broken bool) {
			for _, rule := range byID[station].Rules {
				if rule.Must == "" && !allowed(rule, station, from) {
					u.rule, u.station, u.from, u.file = rule, station, from, p
					calls = append(calls, u)
					broken = true
				}
			}
			return broken
		}
		l := languages[path.Ext(p)]
		unsure := func(line int, what, why string, rules []ruleOn) {
			if len(rules) > 0 {
				doubts = append(doubts, doubt{rules, p, line, what, why})
			}
		}
		onlyOn := func(ids []string) []ruleOn {
			return slices.DeleteFunc(c.against(p, "", true), func(r ruleOn) bool { return !slices.Contains(ids, r.station) })
		}
		f, _ := c.ix.File(p)
		types := map[string]bool{}
		for _, im := range f.Imports {
			for _, name := range im.Types {
				types[name] = true
			}
		}

		seen := map[string]bool{} // modules whose uses were traced
		uses := c.ix.ResolveCalls(p)
		nCalls := len(uses)
		for i, u := range append(uses, c.ix.ResolveMentions(p)...) {
			if types[u.Call.Root] || u.Kind != symbols.Internal {
				continue
			}
			use := call{line: u.Call.Line, to: u.To, symbol: u.Symbol, in: u.Call.In}
			if i >= nCalls {
				use.kind = mentioned
			}
			if !u.Found {
				use.to, _ = c.ix.ResolveModule(p, u.Module)
				own := c.owners(use.to)
				for _, s := range own {
					seen[u.Module] = add(s, use) || seen[u.Module]
				}
				further := slices.DeleteFunc(c.passesOn(use.to), func(s string) bool { return slices.Contains(own, s) })
				unsure(u.Call.Line, u.Symbol+" from "+u.Module, "it is passed on by a file that also passes on code it may not call", onlyOn(further))
				continue
			}
			seen[u.Module] = true
			if i >= nCalls && c.erased(u.To, u.Def.Name) {
				continue
			}
			for _, s := range c.owners(u.To) {
				add(s, use)
			}
			if u.Def.Kind == "reexport" {
				via, _ := c.ix.File(u.To)
				for _, im := range via.Imports {
					if slices.ContainsFunc(im.Specs, func(s lang.Spec) bool { return s.Local == u.Def.Name }) {
						ids, _ := c.outside(u.To, im.Module)
						for _, s := range ids {
							use.to = im.Module
							add(s, use)
						}
					}
				}
			}
			if c.links[u.To] != "" {
				unsure(u.Call.Line, u.Symbol+" from "+u.Module, "it goes through a link", c.against(p, l, true))
			}
		}

		for _, ref := range c.references(p) {
			im := call{line: ref.Line, to: ref.Module, kind: imported}
			ids, sure := c.outside(p, ref.Module)
			if !sure {
				unsure(ref.Line, ref.Module, "the repo has something of its own with the name of that package", onlyOn(ids))
			} else {
				for _, s := range ids {
					add(s, im)
				}
			}
			targets := c.ix.Targets(p, ref.Import)
			if len(targets) == 0 {
				if len(ids) > 0 {
					continue
				}
				if why, named := c.lost(p, ref.Module); why != "" {
					rules := c.against(p, l, !strings.HasPrefix(ref.Module, "."))
					if len(named) > 0 {
						var on []string
						for _, f := range named {
							on = append(on, c.owners(f)...)
						}
						rules = onlyOn(on)
					}
					unsure(ref.Line, ref.Module, why, rules)
				}
				continue
			}
			im.blind, im.covered = ref.blind, seen[ref.Module] && !ref.blind && ref.name == ""
			if ref.name != "" {
				if t, ok := c.ix.Lookup(targets[0], ref.name); ok {
					targets, im.symbol = []string{t.File}, ref.name
					if c.erased(t.File, t.Def.Name) {
						continue
					}
				}
			}
			if c.links[targets[0]] != "" {
				unsure(ref.Line, ref.Module, "it goes through a link", c.against(p, l, true))
			}
			if languages[path.Ext(targets[0])] == "" || c.onlyTypes(targets[0], ref) {
				continue
			}
			im.to = targets[0]
			hits := map[string]int{}
			var hit []string
			for _, to := range targets {
				for _, s := range c.owners(to) {
					hits[s]++
					hit = append(hit, s)
				}
			}
			for _, s := range set(hit) {
				if hits[s] == len(targets) {
					add(s, im)
				} else if !im.covered {
					unsure(ref.Line, ref.Module, "only some of its files may be called", onlyOn([]string{s}))
				}
			}
		}
		for _, load := range f.Loads {
			if load.Module == "" {
				unsure(load.Line, load.Text, "it can load code by a name that is worked out when it runs", c.against(p, l, true))
			}
		}
	}
	return calls, doubts
}

// onlyTypes reports whether ref takes nothing but types from the file it names.
func (c *code) onlyTypes(to string, ref reference) bool {
	if c.declares(to) {
		return !ref.blind
	}
	if len(ref.Specs) == 0 {
		f, ok := c.ix.File(to)
		return !ref.blind && ref.name == "" && ok && len(f.Defs) > 0 && !slices.ContainsFunc(f.Exports, func(e lang.Export) bool { return e.Module != "" }) &&
			!slices.ContainsFunc(f.Defs, func(d lang.Def) bool { return !d.Erased })
	}
	return !slices.ContainsFunc(ref.Specs, func(s lang.Spec) bool {
		if slices.Contains(ref.Types, s.Local) {
			return false
		}
		t, ok := c.ix.Lookup(to, s.Imported)
		return !ok || !c.erased(t.File, t.Def.Name)
	})
}

// passesOn lists the stations whose code file p re-exports, however far away.
func (c *code) passesOn(p string) []string {
	var ids []string
	seen := map[string]bool{p: true}
	for todo := []string{p}; len(todo) > 0; todo = todo[1:] {
		f, ok := c.ix.File(todo[0])
		if !ok {
			continue
		}
		for _, e := range f.Exports {
			if e.Module == "" || e.TypeOnly {
				continue
			}
			out, _ := c.outside(todo[0], e.Module)
			ids = append(ids, out...)
			if to, kind := c.ix.ResolveModule(todo[0], e.Module); kind == symbols.Internal && !seen[to] {
				seen[to] = true
				ids = append(ids, c.owners(to)...)
				todo = append(todo, to)
			}
		}
	}
	return set(ids)
}

// set is v sorted, without repeats, and never nil.
func set(v []string) []string {
	out := append([]string{}, v...)
	slices.Sort(out)
	return slices.Compact(out)
}
