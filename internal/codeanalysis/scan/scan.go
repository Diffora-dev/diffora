// Package scan reads a repo's source files and builds the symbol index.
package scan

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/stationfile/glob"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// UnresolvedImport is an import that points into the repo but matched no file.
type UnresolvedImport struct {
	File, Module string
	Line         int
}

// Declared is a dependency a package.json lists between two stations.
type Declared struct {
	From, To string
	File     string // the package.json
	Dep      string // the dependency's package name
}

// Result is what a scan found.
type Result struct {
	Index      *symbols.Index
	Stations   stations.Result
	Files      int // source files read
	WithErrors int // files the grammar reported syntax errors in
	ErrorFiles []string
	Imports    map[symbols.Kind]int
	Unresolved []UnresolvedImport
	Uses       []symbols.Use  // calls from one station into another
	ImportUses []symbols.Use  // imports from one station into another
	Declared   []Declared     // package.json dependencies from one station's package on another's
	Outside    []OutsideUse   // imports of an outside station's npm packages
	Unclaimed  []PackageCount // outside packages no outside station claims
	Elapsed    time.Duration
}

// Run scans the working tree of the repo at dir. The files to read are the
// ones git tracks at HEAD, read from disk, so uncommitted edits are included
// and deleted files are skipped. stationsFile is relative to dir.
func Run(dir, stationsFile string, p lang.Parser) (Result, error) {
	files, err := repo.Files(dir, "HEAD")
	if err != nil {
		return Result{}, fmt.Errorf("%s is not a git repo with at least one commit: %w", dir, err)
	}
	src, err := os.ReadFile(filepath.Join(dir, stationsFile))
	if err != nil {
		return Result{}, fmt.Errorf("cannot read %s: %w", stationsFile, err)
	}
	sres := stations.Check(string(src), files)
	if sres.Errors() > 0 {
		return Result{Stations: sres}, fmt.Errorf("%s has %d errors; run `diffora check` to see them", stationsFile, sres.Errors())
	}
	return Build(files, func(f string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, f)) }, sres, p)
}

// RunAt scans the repo as it was at commit rev, whatever is on disk. sres is
// the checked station file for that commit.
func RunAt(dir, rev string, sres stations.Result, p lang.Parser) (Result, error) {
	files, err := repo.Files(dir, rev)
	if err != nil {
		return Result{}, err
	}
	var want []string
	for _, f := range files {
		base := path.Base(f)
		if p.Handles(f) || base == "package.json" || base == "go.mod" || base == "tsconfig.json" || strings.HasPrefix(base, "tsconfig.") && strings.HasSuffix(base, ".json") {
			want = append(want, f)
		}
	}
	blobs, err := repo.ReadFiles(dir, rev, want)
	if err != nil {
		return Result{}, err
	}
	return Build(files, func(f string) ([]byte, error) {
		b, ok := blobs[f]
		if !ok {
			return nil, os.ErrNotExist
		}
		return b, nil
	}, sres, p)
}

// Build scans the files listed, reading each through read. sres is the
// checked station file.
func Build(files []string, read func(string) ([]byte, error), sres stations.Result, p lang.Parser) (Result, error) {
	start := time.Now()
	res := Result{Imports: map[symbols.Kind]int{}, Stations: sres}
	owner, err := ownerFunc(res.Stations)
	if err != nil {
		return res, err
	}
	tests, err := symbols.NewTests(sres.Tests, sres.NotTests)
	if err != nil {
		return res, err
	}

	var parsed []lang.File
	fileSet := map[string]bool{}
	for _, f := range files {
		fileSet[f] = true
	}
	for _, f := range files {
		if !p.Handles(f) {
			continue
		}
		b, err := read(f)
		if err != nil {
			continue // tracked but missing (deleted in the working tree)
		}
		lf, err := p.Parse(f, b)
		if err != nil {
			continue
		}
		parsed = append(parsed, lf)
		if lf.HasError {
			res.WithErrors++
			res.ErrorFiles = append(res.ErrorFiles, f)
		}
	}
	res.Files = len(parsed)

	ws := symbols.LoadWorkspace(files, read, func(p string) bool { return fileSet[p] })
	res.Index = symbols.NewIndex(parsed, ws, owner)
	res.Index.SetFiles(files)
	res.Index.SetTests(tests)

	paths := res.Index.Paths()
	sort.Strings(paths)
	for _, fp := range paths {
		f, _ := res.Index.File(fp)
		for _, im := range f.Imports {
			_, kind := res.Index.ResolveModule(fp, im.Module)
			res.Imports[kind]++
			if kind == symbols.Unresolved {
				res.Unresolved = append(res.Unresolved, UnresolvedImport{File: fp, Module: im.Module, Line: im.Line})
			}
		}
	}
	res.Uses = res.Index.CrossStation()
	res.ImportUses = res.Index.CrossImports()
	res.Outside, res.Unclaimed = matchOutside(res.Stations.Stations, res.Index.ExternalImports())
	for _, pk := range ws.Packages() {
		manifest := pk.Dir + "/package.json"
		if pk.Dir == "" {
			manifest = "package.json"
		}
		from := owner(manifest)
		if from == "" {
			continue
		}
		for _, dep := range pk.Deps {
			target, _, ok := ws.Lookup(dep)
			if !ok {
				continue
			}
			tm := target.Dir + "/package.json"
			if target.Dir == "" {
				tm = "package.json"
			}
			to := owner(tm)
			if to == "" || to == from {
				continue
			}
			res.Declared = append(res.Declared, Declared{From: from, To: to, File: manifest, Dep: dep})
		}
	}
	res.Elapsed = time.Since(start)
	return res, nil
}

// ownerFunc returns a function mapping a path to the id of the station whose
// globs match it ("" when none do). Outside stations own no files.
func ownerFunc(r stations.Result) (func(string) string, error) {
	type compiled struct {
		id   string
		pats []*glob.Pattern
	}
	var cs []compiled
	for _, s := range r.Stations {
		if s.Outside {
			continue
		}
		c := compiled{id: s.ID}
		for _, g := range s.Files {
			p, err := glob.Compile(g)
			if err != nil {
				return nil, fmt.Errorf("station %s: %w", s.ID, err)
			}
			c.pats = append(c.pats, p)
		}
		cs = append(cs, c)
	}
	cache := map[string]string{}
	return func(path string) string {
		if id, ok := cache[path]; ok {
			return id
		}
		id := ""
	outer:
		for _, c := range cs {
			for _, p := range c.pats {
				if p.Match(path) {
					id = c.id
					break outer
				}
			}
		}
		cache[path] = id
		return id
	}, nil
}
