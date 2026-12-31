package symbols

import (
	"path"
	"sort"
	"strings"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

// Kind says where an import points.
type Kind string

const (
	Internal   Kind = "internal"   // a file in this repo
	External   Kind = "external"   // an npm package outside the repo
	Unresolved Kind = "unresolved" // a repo or workspace path with no matching file
)

// Index holds the parsed files and answers resolution questions.
type Index struct {
	files  map[string]*lang.File
	assets map[string]bool // repo files that are not parsed: JSON, styles, images, declaration files
	ws     Workspace
	owner  func(path string) string
	tabs   *langTables // lookup tables for Python, Java, Go and C#
	tests  func(string) bool
}

// NewIndex builds an index. owner maps a repo-relative path to its station id
// ("" when no station owns it).
func NewIndex(files []lang.File, ws Workspace, owner func(string) string) *Index {
	ix := &Index{files: map[string]*lang.File{}, ws: ws, owner: owner}
	for i := range files {
		ix.files[files[i].Path] = &files[i]
	}
	ix.buildTables()
	return ix
}

// SetFiles tells the index every file in the repo. Those it did not parse
// (JSON, styles, images) become assets: an import that lands on one resolves,
// and counts as a use of the station that owns it.
func (ix *Index) SetFiles(all []string) {
	ix.assets = map[string]bool{}
	for _, p := range all {
		if _, parsed := ix.files[p]; !parsed {
			ix.assets[p] = true
		}
	}
}

func (ix *Index) SetTests(isTest func(string) bool) { ix.tests = isTest }

func (ix *Index) IsTest(p string) bool {
	if ix.tests == nil {
		return IsTest(p)
	}
	return ix.tests(p)
}

// IsAsset reports whether p is a repo file the index did not parse.
func (ix *Index) IsAsset(p string) bool { return ix.assets[p] }

// File returns the parsed file at path.
func (ix *Index) File(p string) (*lang.File, bool) { f, ok := ix.files[p]; return f, ok }

// Owner returns the station that owns path, or "".
func (ix *Index) Owner(p string) string {
	if ix.owner == nil {
		return ""
	}
	return ix.owner(p)
}

// Paths returns every indexed file path (unordered).
func (ix *Index) Paths() []string {
	out := make([]string, 0, len(ix.files))
	for p := range ix.files {
		out = append(out, p)
	}
	return out
}

func (ix *Index) resolveFile(p string) (string, bool) {
	p = path.Clean(p)
	ext := path.Ext(p)
	base := strings.TrimSuffix(p, ext)
	var tries []string
	switch ext {
	case ".js", ".jsx", ".cjs":
		tries = []string{base + ".ts", base + ".tsx", base + ".d.ts", p, base + ".jsx"}
	case ".mjs":
		tries = []string{base + ".ts", base + ".tsx", base + ".mts", p}
	default:
		tries = []string{p + ".ts", p + ".tsx", p, p + ".d.ts", p + ".js", p + ".jsx"}
	}
	tries = append(tries, p+"/index.ts", p+"/index.tsx", base+"/index.ts",
		p+"/index.d.ts", p+"/index.js", p+"/index.jsx", p, p+".mts")
	for _, t := range tries {
		if _, ok := ix.files[t]; ok || ix.assets[t] {
			return t, true
		}
	}
	return "", false
}

// ResolveModule maps an import specifier, seen in file from, to a repo file.
func (ix *Index) ResolveModule(from, spec string) (string, Kind) {
	switch path.Ext(from) {
	case ".py":
		return ix.resolvePython(from, spec)
	case ".java":
		return ix.resolveJava(from, spec)
	case ".cs":
		return ix.resolveCS(spec)
	case ".go":
		return ix.resolveGo(from, spec)
	}
	if strings.HasPrefix(spec, ".") {
		if f, ok := ix.resolveFile(path.Join(path.Dir(from), spec)); ok {
			return f, Internal
		}
		return "", Unresolved
	}
	if cands, matched := ix.ws.resolveAlias(from, spec); len(cands) > 0 {
		for _, c := range cands {
			if f, ok := ix.resolveFile(c); ok {
				return f, Internal
			}
		}
		if matched {
			return "", Unresolved
		}
	}
	pkg, sub, ok := ix.ws.Lookup(spec)
	if !ok {
		return "", External
	}
	if sub == "" {
		if pkg.Entry != "" {
			if _, ok := ix.files[pkg.Entry]; ok {
				return pkg.Entry, Internal
			}
		}
		return "", Unresolved
	}
	for _, base := range []string{path.Join(pkg.Dir, sub), path.Join(pkg.Dir, "src", sub)} {
		if f, ok := ix.resolveFile(base); ok {
			return f, Internal
		}
	}
	return "", Unresolved
}

// Targets lists every repo file that import im, seen in file from, can reach: all
// files of a Go package or a Java wildcard, and the submodules a Python import names.
func (ix *Index) Targets(from string, im lang.Import) []string {
	if path.Ext(from) == ".cs" && len(ix.tabs.csTypes[im.Module]) == 0 {
		return ix.tabs.csByNamespace[im.Module]
	}
	if path.Ext(from) == ".py" {
		var subs []string
		for _, s := range im.Specs {
			if s.Imported == "*" {
				continue
			}
			if to, kind := ix.resolvePython(from, pySubmodule(im.Module, s.Imported)); kind == Internal {
				subs = append(subs, to)
			}
		}
		if len(subs) > 0 {
			return subs
		}
	}
	if pkg, star := strings.CutSuffix(im.Module, ".*"); star && path.Ext(from) == ".java" && len(ix.tabs.javaByPkg[pkg]) > 0 {
		return ix.tabs.javaByPkg[pkg]
	}
	to, kind := ix.ResolveModule(from, im.Module)
	if kind != Internal {
		return nil
	}
	if path.Ext(from) == ".go" {
		return ix.goPackageFiles(to)
	}
	return []string{to}
}

// Target is where a symbol is defined.
type Target struct {
	File   string
	Symbol string
	Def    lang.Def
}

// Lookup finds where symbol, as seen from file p, is defined. It follows
// `export { x } from`, `export { a as b }` and `export * from`.
func (ix *Index) Lookup(p, symbol string) (Target, bool) {
	return ix.lookup(p, symbol, map[string]bool{})
}

func (ix *Index) lookup(p, symbol string, seen map[string]bool) (Target, bool) {
	key := p + "\x00" + symbol
	if seen[key] {
		return Target{}, false
	}
	seen[key] = true
	f, ok := ix.files[p]
	if !ok {
		return Target{}, false
	}
	for _, d := range f.Defs {
		if d.Name == symbol {
			return Target{File: p, Symbol: symbol, Def: d}, true
		}
	}
	if t, ok := ix.lookupLang(p, symbol); ok {
		return t, true
	}
	for _, e := range f.Exports {
		if e.Name != symbol || e.Name == "*" {
			continue
		}
		if e.Module != "" {
			if to, kind := ix.ResolveModule(p, e.Module); kind == Internal {
				if ix.assets[to] {
					return Target{File: to, Symbol: symbol}, true
				}
				if t, ok := ix.lookup(to, e.Original, seen); ok {
					return t, true
				}
			}
		} else {
			if e.Original != symbol {
				if t, ok := ix.lookup(p, e.Original, seen); ok {
					return t, true
				}
			}
			// `import X from "./x"; export { X }` and `export default X`
			if t, ok := ix.viaImport(p, e.Original, seen); ok {
				return t, true
			}
		}
	}
	for _, e := range f.Exports {
		if e.Name == "*" && e.Module != "" {
			if to, kind := ix.ResolveModule(p, e.Module); kind == Internal {
				if t, ok := ix.lookup(to, symbol, seen); ok {
					return t, true
				}
			}
		}
	}
	if symbol == "default" {
		// No recorded default export: components are conventionally the
		// definition named like the file (Cart.tsx defines Cart).
		base := strings.TrimSuffix(path.Base(p), path.Ext(p))
		for _, d := range f.Defs {
			if d.Name == base {
				return Target{File: p, Symbol: base, Def: d}, true
			}
		}
	}
	return Target{}, false
}

// viaImport follows a name that file p imports and passes along. A name from
// an npm package ends the chain at p itself: the file re-exports the package's
// name, so uses of it land there.
func (ix *Index) viaImport(p, local string, seen map[string]bool) (Target, bool) {
	f, ok := ix.files[p]
	if !ok {
		return Target{}, false
	}
	for _, im := range f.Imports {
		for _, s := range im.Specs {
			if s.Local != local {
				continue
			}
			to, kind := ix.ResolveModule(p, im.Module)
			switch kind {
			case External:
				end := im.EndLine
				if end < im.Line {
					end = im.Line
				}
				return Target{File: p, Symbol: local, Def: lang.Def{Name: local, Kind: "reexport", StartLine: im.Line, EndLine: end}}, true
			case Internal:
				if ix.assets[to] || s.Imported == "*" {
					return Target{File: to, Symbol: local}, true
				}
				if t, ok := ix.lookup(to, s.Imported, seen); ok {
					return t, true
				}
			}
		}
	}
	return Target{}, false
}

// Resolved is one call traced to where it lands.
type Resolved struct {
	From   string // file with the call
	Call   lang.Call
	Module string   // the import specifier
	Symbol string   // the name looked up in that module
	Kind   Kind     // where the module points
	To     string   // defining file, when found
	Def    lang.Def // the definition, when found
	Found  bool     // the defining file and symbol were found
}

// ResolveCalls traces every call in file p that goes through an import.
// Calls on local variables and same-file calls are not included.
func (ix *Index) ResolveCalls(p string) []Resolved {
	f, ok := ix.files[p]
	if !ok {
		return nil
	}
	if path.Ext(p) == ".cs" {
		return ix.csCalls(p, f)
	}
	locals := map[string]localImport{}
	for _, im := range f.Imports {
		for _, s := range im.Specs {
			locals[ix.boundName(p, im, s)] = localImport{im.Module, s.Imported}
		}
	}
	isJava := path.Ext(p) == ".java"
	var out []Resolved
	for _, c := range f.Calls {
		l, ok := locals[c.Root]
		if !ok && isJava && c.Root != "" {
			// A class in the same package, or one a wildcard import brings in.
			if mod, found := ix.javaImplicit(f, c.Root); found {
				l, ok = localImport{mod, c.Root}, true
			}
		}
		if !ok || c.Root == "" {
			continue
		}
		sym := l.imported
		switch sym {
		case "*":
			sym = member(p, l.module, c.Callee)
			if sym == "" {
				continue
			}
		}
		out = append(out, ix.resolveName(Resolved{From: p, Call: c, Module: l.module, Symbol: sym}, l.imported, c.Callee))
	}
	return out
}

// ResolveRefs traces the imported names that file p mentions without calling
// them (a table object, a constant, a type, a function passed along). One
// result per name and file, at its first mention. Names that p calls are
// already covered by ResolveCalls. The Call field holds the mention, with
// Callee set to the name the file uses.
func (ix *Index) ResolveRefs(p string) []Resolved {
	f, ok := ix.files[p]
	if !ok || len(f.Refs) == 0 {
		return nil
	}
	called := map[string]bool{}
	for _, c := range f.Calls {
		called[c.Root] = true
	}
	first := map[string][]lang.Ref{}
	for _, r := range f.Refs {
		if !called[r.Name] && first[r.Name] == nil {
			first[r.Name] = []lang.Ref{r}
		}
	}
	return ix.resolveRefs(p, f, first)
}

// ResolveMentions traces every mention of an imported name in file p, but for
// those that ResolveCalls covers.
func (ix *Index) ResolveMentions(p string) []Resolved {
	f, ok := ix.files[p]
	if !ok {
		return nil
	}
	type at struct {
		name string
		line int
	}
	called := map[at]bool{}
	for _, c := range f.Calls {
		called[at{c.Root, c.Line}] = true
	}
	all := map[string][]lang.Ref{}
	for _, r := range f.Refs {
		if !called[at{r.Name, r.Line}] {
			all[r.Name] = append(all[r.Name], r)
		}
	}
	return ix.resolveRefs(p, f, all)
}

func (ix *Index) resolveRefs(p string, f *lang.File, refs map[string][]lang.Ref) []Resolved {
	var out []Resolved
	for _, im := range f.Imports {
		for _, s := range im.Specs {
			name := ix.boundName(p, im, s)
			for _, r := range refs[name] {
				use := Resolved{From: p, Call: lang.Call{Callee: name, Name: name, Root: name, Line: r.Line, In: r.In}, Module: im.Module, Symbol: s.Imported}
				res := ix.resolveName(use, s.Imported, "")
				if r.Member != "" {
					if m := ix.resolveName(use, s.Imported, name+"."+r.Member); m.Found {
						res = m
					}
				}
				out = append(out, res)
			}
		}
	}
	return out
}

func (ix *Index) resolveName(r Resolved, imported, callee string) Resolved {
	to, kind := ix.ResolveModule(r.From, r.Module)
	r.Kind = kind
	if kind == Internal {
		if ix.assets[to] || r.Symbol == "*" {
			r.To, r.Found = to, true
		} else if t, ok := ix.Lookup(to, r.Symbol); ok {
			r.To, r.Def, r.Found = t.File, t.Def, true
			r = ix.refine(r, r.From, callee)
		} else if t, ok := ix.viaSubmodule(r.From, r.Module, imported, callee); ok {
			r.To, r.Def, r.Found = t.File, t.Def, true
		}
	} else if path.Ext(r.From) == ".py" {
		if t, ok := ix.viaSubmodule(r.From, r.Module, imported, callee); ok {
			r.Kind, r.To, r.Def, r.Found = Internal, t.File, t.Def, true
		}
	}
	return r
}

// secondSegment returns "b" for "a.b.c(...)" and "" for a bare name.
func secondSegment(callee string) string {
	if i := strings.IndexByte(callee, '('); i >= 0 {
		callee = callee[:i]
	}
	parts := strings.Split(callee, ".")
	if len(parts) < 2 {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

// IsTest reports whether a path looks like test code.
func IsTest(p string) bool {
	base := path.Base(p)
	if strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") || strings.Contains(base, ".e2e.") {
		return true
	}
	switch path.Ext(base) {
	case ".go":
		if strings.HasSuffix(base, "_test.go") {
			return true
		}
	case ".py":
		if strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py") || base == "conftest.py" {
			return true
		}
	case ".cs":
		if strings.HasSuffix(base, "Tests.cs") {
			return true
		}
		for _, seg := range strings.Split(path.Dir(p), "/") {
			if strings.HasSuffix(seg, ".Tests") {
				return true
			}
		}
	case ".java":
		name := strings.TrimSuffix(base, ".java")
		if strings.HasSuffix(name, "Test") || strings.HasSuffix(name, "Tests") || strings.HasSuffix(name, "IT") ||
			(strings.HasPrefix(name, "Test") && len(name) > 4 && name[4] >= 'A' && name[4] <= 'Z') { // TestClock, not Testimonial
			return true
		}
	}
	for _, seg := range strings.Split(path.Dir(p), "/") {
		if seg == "test" || seg == "tests" || seg == "__tests__" || seg == "__mocks__" || seg == "e2e" {
			return true
		}
	}
	return false
}

// Site is one call that crosses from one station to another.
type Site struct {
	File   string
	Line   int
	Callee string
	To     string
	Symbol string
	In     string // enclosing definition in the calling file
	Ref    bool   // a mention of the imported name that is not a call
	Kind   string `json:",omitempty"` // what the symbol is: function, class, const, type, ...
}

// Use is the calls found from one station to another.
type Use struct {
	From, To string
	Sites    []Site
}

// CrossStation finds the uses (calls, and mentions of imported names that are not calls) that cross from one station into another.
// Test files do not count, and neither do unowned files.
func (ix *Index) CrossStation() []Use {
	return ix.groupUses(func(p, from string, add func(string, Site)) {
		all := ix.ResolveCalls(p)
		nCalls := len(all)
		all = append(all, ix.ResolveRefs(p)...)
		for i, r := range all {
			if !r.Found {
				continue
			}
			if to := ix.Owner(r.To); to != "" && to != from {
				add(to, Site{File: p, Line: r.Call.Line, Callee: r.Call.Callee, To: r.To, Symbol: r.Symbol, In: r.Call.In, Ref: i >= nCalls, Kind: r.Def.Kind})
			}
		}
	})
}

// CrossImports finds the imports that cross from one station into another,
// whether or not anything imported is called. Test files do not count. Each
// site's Callee holds the module specifier and To the file it resolves to.
func (ix *Index) CrossImports() []Use {
	return ix.groupUses(func(p, from string, add func(string, Site)) {
		f, _ := ix.File(p)
		for _, im := range f.Imports {
			if path.Ext(p) == ".cs" {
				// A namespace may include more than one station. Record
				// each imported station, not an arbitrary first file.
				seen := map[string]bool{}
				for _, target := range ix.Targets(p, im) {
					if to := ix.Owner(target); to != "" && to != from && !seen[to] {
						add(to, Site{File: p, Line: im.Line, Callee: im.Module, To: target})
						seen[to] = true
					}
				}
				continue
			}
			target, kind := ix.ResolveModule(p, im.Module)
			if kind != Internal {
				continue
			}
			if to := ix.Owner(target); to != "" && to != from {
				add(to, Site{File: p, Line: im.Line, Callee: im.Module, To: target})
			}
		}
	})
}

// ExternalImports finds the imports of packages outside the repo (npm
// packages), grouped by the station that imports them. Test files do not
// count. Each site's Callee holds the module specifier.
func (ix *Index) ExternalImports() []Use {
	return ix.groupUses(func(p, from string, add func(string, Site)) {
		f, _ := ix.File(p)
		for _, im := range f.Imports {
			if _, kind := ix.ResolveModule(p, im.Module); kind == External {
				add("", Site{File: p, Line: im.Line, Callee: im.Module})
			}
		}
	})
}

func (ix *Index) groupUses(visit func(p, from string, add func(to string, s Site))) []Use {
	type key struct{ from, to string }
	byPair := map[key]*Use{}
	var order []key
	paths := ix.Paths()
	sort.Strings(paths)
	for _, p := range paths {
		if ix.IsTest(p) {
			continue
		}
		from := ix.Owner(p)
		if from == "" {
			continue
		}
		visit(p, from, func(to string, s Site) {
			k := key{from, to}
			u := byPair[k]
			if u == nil {
				u = &Use{From: from, To: to}
				byPair[k] = u
				order = append(order, k)
			}
			u.Sites = append(u.Sites, s)
		})
	}
	out := make([]Use, 0, len(order))
	for _, k := range order {
		out = append(out, *byPair[k])
	}
	return out
}
