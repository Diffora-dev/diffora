package symbols

import (
	"path"
	"sort"
	"strings"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

// Everything in this file is how one import specifier becomes a repo file for
// Python, Java, Go and C#. TypeScript's rules are in symbols.go and tsconfig.go.
//
// Each language answers three questions the same way:
//   - Internal: a file (or, for Go, a folder's file) in this repo defines it.
//   - Unresolved: it looks like it points into this repo but nothing matches.
//   - External: anything else (standard library, third-party packages).

// langTables is what the resolvers look names up in. It is built once, from
// the parsed files.
type langTables struct {
	pyMods        map[string]string   // dotted module name -> file
	pyTop         map[string]bool     // first segment of every Python module in the repo
	javaTypes     map[string]string   // full class name (pkg.Outer.Inner) -> file
	javaPkgs      map[string]bool     // every declared package
	javaByPkg     map[string][]string // package -> the files that declare top-level types in it
	goDirs        map[string][]string // folder -> its non-test .go files
	csTypes       map[string][]string // full C# type name -> defining files
	csByNamespace map[string][]string // namespace -> files declaring types directly in it
	csTop         map[string]bool     // first segment of each declared C# namespace
}

func (ix *Index) buildTables() {
	t := &langTables{
		pyMods: map[string]string{}, pyTop: map[string]bool{},
		javaTypes: map[string]string{}, javaPkgs: map[string]bool{}, javaByPkg: map[string][]string{},
		goDirs:  map[string][]string{},
		csTypes: map[string][]string{}, csByNamespace: map[string][]string{}, csTop: map[string]bool{},
	}
	paths := ix.Paths()
	sort.Strings(paths)

	// Python: a module is importable from every source root. The repo root is
	// one; so is the folder holding any top-level package (a folder with an
	// __init__.py whose parent has none), and src/ when it holds Python.
	hasInit := map[string]bool{}
	for _, p := range paths {
		if path.Ext(p) == ".py" && path.Base(p) == "__init__.py" {
			hasInit[dirOf(p)] = true
		}
	}
	roots := map[string]bool{"": true}
	for d := range hasInit {
		if parent := dirOf(d); d != "" && !hasInit[parent] {
			roots[parent] = true
		}
	}
	for _, p := range paths {
		if path.Ext(p) == ".py" && strings.HasPrefix(p, "src/") {
			roots["src"] = true
			break
		}
	}
	rootList := make([]string, 0, len(roots))
	for r := range roots {
		rootList = append(rootList, r)
	}
	sort.Strings(rootList)

	for _, p := range paths {
		switch path.Ext(p) {
		case ".py":
			for _, r := range rootList {
				rel := p
				if r != "" {
					if !strings.HasPrefix(p, r+"/") {
						continue
					}
					rel = p[len(r)+1:]
				}
				mod := strings.TrimSuffix(rel, ".py")
				if path.Base(rel) == "__init__.py" {
					mod = dirOf(rel)
				}
				mod = strings.ReplaceAll(mod, "/", ".")
				if mod == "" || mod == "." {
					continue
				}
				if _, ok := t.pyMods[mod]; !ok {
					t.pyMods[mod] = p
				}
				t.pyTop[strings.SplitN(mod, ".", 2)[0]] = true
			}
		case ".java":
			f := ix.files[p]
			t.javaPkgs[f.Package] = true
			top := false
			for _, d := range f.Defs {
				if d.Kind != "class" && d.Kind != "type" {
					continue
				}
				key := d.Name
				if f.Package != "" {
					key = f.Package + "." + d.Name
				}
				if _, ok := t.javaTypes[key]; !ok {
					t.javaTypes[key] = p
				}
				top = top || !strings.Contains(d.Name, ".")
			}
			if top {
				t.javaByPkg[f.Package] = append(t.javaByPkg[f.Package], p)
			}
		case ".cs":
			f := ix.files[p]
			some := false
			for _, d := range f.Defs {
				if d.Kind != "class" && d.Kind != "type" {
					continue
				}
				full := csQualified(f.Package, d.Name)
				// Duplicate declarations, even in the same file, may be
				// partial or differently-parameterized types. Do not guess.
				t.csTypes[full] = append(t.csTypes[full], p)
				some = true
			}
			if some && f.Package != "" {
				t.csByNamespace[f.Package] = append(t.csByNamespace[f.Package], p)
				root, _, _ := strings.Cut(f.Package, ".")
				t.csTop[root] = true
			}
		case ".go":
			if !strings.HasSuffix(p, "_test.go") {
				d := dirOf(p)
				t.goDirs[d] = append(t.goDirs[d], p)
			}
		}
	}
	ix.tabs = t
}

// dirOf is path.Dir with "" for the repo root.
func dirOf(p string) string {
	d := path.Dir(p)
	if d == "." {
		return ""
	}
	return d
}

// ---- Python ----

func (ix *Index) resolvePython(from, spec string) (string, Kind) {
	t := ix.tabs
	if strings.HasPrefix(spec, ".") {
		dots := len(spec) - len(strings.TrimLeft(spec, "."))
		rest := strings.ReplaceAll(spec[dots:], ".", "/")
		base := dirOf(from)
		for i := 1; i < dots; i++ {
			base = dirOf(base)
		}
		target := path.Join(base, rest)
		cands := []string{path.Join(target, "__init__.py")}
		if rest != "" {
			cands = []string{target + ".py", path.Join(target, "__init__.py")}
		}
		for _, c := range cands {
			if _, ok := ix.files[c]; ok {
				return c, Internal
			}
		}
		return "", Unresolved
	}
	if f, ok := t.pyMods[spec]; ok {
		return f, Internal
	}
	if t.pyTop[strings.SplitN(spec, ".", 2)[0]] {
		return "", Unresolved
	}
	return "", External
}

// pySubmodule handles `from pkg import sub`, where sub is a module and not a
// name defined in pkg/__init__.py: it returns the module spec for pkg.sub.
func pySubmodule(module, name string) string {
	if strings.HasSuffix(module, ".") {
		return module + name
	}
	return module + "." + name
}

// ---- Java ----

func (ix *Index) resolveJava(from, spec string) (string, Kind) {
	t := ix.tabs
	if pkg, ok := strings.CutSuffix(spec, ".*"); ok {
		if files := t.javaByPkg[pkg]; len(files) > 0 {
			return files[0], Internal
		}
		if f, ok := t.javaTypes[pkg]; ok { // import com.foo.Outer.*; (nested types)
			return f, Internal
		}
		if t.javaPkgs[pkg] {
			return "", Unresolved
		}
		return "", External
	}
	if f, ok := t.javaTypes[spec]; ok {
		return f, Internal
	}
	if i := strings.LastIndexByte(spec, '.'); i > 0 {
		head := spec[:i]
		if t.javaPkgs[head] {
			return "", Unresolved
		}
		if _, ok := t.javaTypes[head]; ok { // a member of a known class that is not a type
			return t.javaTypes[head], Internal
		}
	}
	return "", External
}

// javaImplicit finds the class a bare name means when the file has no import
// for it: a class in the same package, or one a wildcard import brings in.
func (ix *Index) javaImplicit(f *lang.File, name string) (module string, ok bool) {
	t := ix.tabs
	key := name
	if f.Package != "" {
		key = f.Package + "." + name
	}
	if _, found := t.javaTypes[key]; found {
		return key, true
	}
	for _, im := range f.Imports {
		if pkg, star := strings.CutSuffix(im.Module, ".*"); star {
			if _, found := t.javaTypes[pkg+"."+name]; found {
				return pkg + "." + name, true
			}
		}
	}
	return "", false
}

// ---- Go ----

func (ix *Index) resolveGo(from, spec string) (string, Kind) {
	t := ix.tabs
	best, bestDir := -1, ""
	for _, m := range ix.ws.gomods {
		if spec == m.Path || strings.HasPrefix(spec, m.Path+"/") {
			if len(m.Path) > best {
				best = len(m.Path)
				bestDir = path.Join(m.Dir, strings.TrimPrefix(strings.TrimPrefix(spec, m.Path), "/"))
				if bestDir == "." {
					bestDir = ""
				}
			}
		}
	}
	if best >= 0 {
		if files := t.goDirs[bestDir]; len(files) > 0 {
			return files[0], Internal
		}
		return "", Unresolved
	}
	if len(ix.ws.gomods) == 0 {
		// No go.mod in the repo: take the folder whose path ends the import path.
		pick := ""
		for d, files := range t.goDirs {
			if d != "" && strings.HasSuffix(spec, "/"+d) && len(d) > len(pick) && len(files) > 0 {
				pick = d
			}
		}
		if pick != "" {
			return t.goDirs[pick][0], Internal
		}
	}
	return "", External
}

// goPackageFiles returns every non-test file in the folder of p.
func (ix *Index) goPackageFiles(p string) []string { return ix.tabs.goDirs[dirOf(p)] }

// ---- shared by call and reference tracing ----

// lookupLang is the part of Lookup that differs by language, tried after the
// file's own definitions.
func (ix *Index) lookupLang(p, symbol string) (Target, bool) {
	switch path.Ext(p) {
	case ".go":
		// A Go package is a folder: the name may be defined in a sibling file.
		for _, q := range ix.goPackageFiles(p) {
			if q == p {
				continue
			}
			if f, ok := ix.files[q]; ok {
				for _, d := range f.Defs {
					if d.Name == symbol {
						return Target{File: q, Symbol: symbol, Def: d}, true
					}
				}
			}
		}
	case ".java":
		// `import static a.Util.helper` names a member of Util.
		if f, ok := ix.files[p]; ok {
			for _, d := range f.Defs {
				if d.Kind == "method" && strings.HasSuffix(d.Name, "."+symbol) {
					return Target{File: p, Symbol: symbol, Def: d}, true
				}
			}
		}
	}
	return Target{}, false
}

// member is the name looked up in a namespace import: for `import a.b`,
// the call `a.b.f()` reaches f; for `import a.b as c`, `c.f()` does too.
func member(path_, module, callee string) string {
	if strings.HasSuffix(path_, ".py") && strings.HasPrefix(callee, module+".") {
		rest := callee[len(module)+1:]
		if i := strings.IndexAny(rest, ".("); i >= 0 {
			rest = rest[:i]
		}
		return rest
	}
	return secondSegment(callee)
}

// viaSubmodule handles `from pkg import sub` when sub is a module of pkg and
// not a name pkg's __init__.py defines. callee is the call on it (sub.f), or
// "" for a mention.
func (ix *Index) viaSubmodule(p, module, imported, callee string) (Target, bool) {
	if path.Ext(p) != ".py" || imported == "*" {
		return Target{}, false
	}
	to, kind := ix.resolvePython(p, pySubmodule(module, imported))
	if kind != Internal {
		return Target{}, false
	}
	if callee == "" {
		return Target{File: to}, true
	}
	if sym := secondSegment(callee); sym != "" {
		return ix.Lookup(to, sym)
	}
	return Target{}, false
}

// boundName is the name code uses for an import. Without an alias, Go binds the
// package's own name, which can differ from the end of the import path.
func (ix *Index) boundName(from string, im lang.Import, s lang.Spec) string {
	if path.Ext(from) != ".go" || im.Alias {
		return s.Local
	}
	to, kind := ix.resolveGo(from, im.Module)
	if kind != Internal {
		return s.Local
	}
	for _, p := range ix.goPackageFiles(to) {
		if name := ix.files[p].Package; name != "" && name != "main" {
			return name
		}
	}
	return s.Local
}

// refine moves a call on an imported class to the method it names, when the
// class defines it: `Baz.make()` lands on Baz.make, not on Baz. Only for
// languages where classes are imported by name.
func (ix *Index) refine(r Resolved, p, callee string) Resolved {
	if ext := path.Ext(p); (ext != ".java" && ext != ".py") || r.Def.Kind != "class" {
		return r
	}
	segs := strings.Split(callee, ".")
	for i := 0; i+1 < len(segs); i++ {
		if segs[i] != r.Symbol {
			continue
		}
		name := r.Def.Name + "." + segs[i+1]
		if f, ok := ix.files[r.To]; ok {
			for _, d := range f.Defs {
				if d.Name == name {
					r.Def = d
					return r
				}
			}
		}
		break
	}
	return r
}

// localImport is one name a file's code can use, and where it comes from.
type localImport struct{ module, imported string }
