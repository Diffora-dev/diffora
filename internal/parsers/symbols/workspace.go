// Package symbols answers one question about a repo's code: which file, and
// which station, does a call end up in? It works from lang.File values, so it
// needs no parser and is tested with small hand-made files.
package symbols

import (
	"encoding/json"
	"path"
	"sort"
	"strings"
)

// Package is a workspace package: a package.json with a name.
type Package struct {
	Name  string
	Dir   string   // repo-relative folder
	Entry string   // repo-relative entry file, "" when none is found
	Deps  []string // names in dependencies, peerDependencies and optionalDependencies (not devDependencies)
}

// Workspace maps package names (such as "@acme/notifications") to folders.
type Workspace struct {
	pkgs   []Package
	ts     map[string]tsConfig // tsconfig.json by folder
	gomods []goModule          // go.mod files: module path and folder
}

// goModule is one go.mod: the import path its module is known by and the folder it sits in.
type goModule struct{ Path, Dir string }

// Packages returns the packages found, in the order of the file list.
func (w Workspace) Packages() []Package { return w.pkgs }

// LoadWorkspace reads every package.json in files (a list of repo-relative
// paths). exists reports whether a repo-relative source file is known, which
// is how entry points such as "./dist/index.js" are mapped back to "src/index.ts".
func LoadWorkspace(files []string, read func(string) ([]byte, error), exists func(string) bool) Workspace {
	w := Workspace{ts: map[string]tsConfig{}}
	for _, f := range files {
		if path.Base(f) == "go.mod" && !strings.Contains(f, "vendor/") {
			if b, err := read(f); err == nil {
				if m := goModulePath(b); m != "" {
					dir := path.Dir(f)
					if dir == "." {
						dir = ""
					}
					w.gomods = append(w.gomods, goModule{Path: m, Dir: dir})
				}
			}
		}
	}
	for _, f := range files {
		if path.Base(f) == "tsconfig.json" && !strings.Contains(f, "node_modules/") {
			if c, ok := loadTSConfig(f, read, exists, 0); ok && (len(c.patterns) > 0 || c.baseURL != "") {
				w.ts[c.dir] = c
			}
		}
	}
	for _, f := range files {
		if path.Base(f) != "package.json" || strings.Contains(f, "node_modules/") {
			continue
		}
		b, err := read(f)
		if err != nil {
			continue
		}
		var pj struct {
			Name    string                     `json:"name"`
			Main    string                     `json:"main"`
			Types   string                     `json:"types"`
			Exports json.RawMessage            `json:"exports"`
			Deps    map[string]json.RawMessage `json:"dependencies"`
			Peer    map[string]json.RawMessage `json:"peerDependencies"`
			Opt     map[string]json.RawMessage `json:"optionalDependencies"`
		}
		if json.Unmarshal(b, &pj) != nil || pj.Name == "" {
			continue
		}
		dir := path.Dir(f)
		if dir == "." {
			dir = ""
		}
		p := Package{Name: pj.Name, Dir: dir}
		for _, m := range []map[string]json.RawMessage{pj.Deps, pj.Peer, pj.Opt} {
			for name := range m {
				p.Deps = append(p.Deps, name)
			}
		}
		sort.Strings(p.Deps)
		var cands []string
		cands = append(cands, exportsRoot(pj.Exports)...)
		cands = append(cands, pj.Types, pj.Main)
		for _, c := range cands {
			if e := sourceFor(join(dir, c), exists); e != "" {
				p.Entry = e
				break
			}
		}
		if p.Entry == "" {
			for _, c := range []string{"src/index.ts", "src/index.tsx", "index.ts", "index.tsx"} {
				if exists(join(dir, c)) {
					p.Entry = join(dir, c)
					break
				}
			}
		}
		w.pkgs = append(w.pkgs, p)
	}
	return w
}

// exportsRoot returns the file names the "." entry of an exports field points
// to, whether it is a string or a map of conditions.
func exportsRoot(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []string{s}
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	if dot, ok := m["."]; ok {
		return exportsRoot(dot)
	}
	var out []string
	for _, k := range []string{"types", "import", "default", "require"} {
		if v, ok := m[k]; ok {
			out = append(out, exportsRoot(v)...)
		}
	}
	return out
}

// sourceFor maps a built file name to the source file next to it ("./dist/x.js"
// becomes "x.ts" only if that file exists). It tries the name as written first.
func sourceFor(p string, exists func(string) bool) string {
	if p == "" {
		return ""
	}
	if exists(p) {
		return p
	}
	base := strings.TrimSuffix(p, path.Ext(p))
	for _, ext := range []string{".ts", ".tsx"} {
		if exists(base + ext) {
			return base + ext
		}
	}
	return ""
}

// join joins a folder and a possibly "./"-prefixed relative path.
func join(dir, rel string) string {
	if rel == "" {
		return ""
	}
	return path.Clean(path.Join(dir, rel))
}

// Lookup finds the workspace package a module specifier names. A subpath
// such as "@acme/ui/button" returns the package and "button".
func (w Workspace) Lookup(spec string) (Package, string, bool) {
	best := -1
	for i, p := range w.pkgs {
		if spec == p.Name || strings.HasPrefix(spec, p.Name+"/") {
			if best < 0 || len(p.Name) > len(w.pkgs[best].Name) {
				best = i
			}
		}
	}
	if best < 0 {
		return Package{}, "", false
	}
	p := w.pkgs[best]
	return p, strings.TrimPrefix(strings.TrimPrefix(spec, p.Name), "/"), true
}

// goModulePath reads the module path from the `module` line of a go.mod.
func goModulePath(b []byte) string {
	for _, line := range strings.Split(string(b), "\n") {
		line, _, _ = strings.Cut(line, "//")
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "module"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			return strings.Trim(strings.TrimSpace(rest), "\"`")
		}
	}
	return ""
}
