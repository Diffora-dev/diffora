package filegraph

import (
	"sort"

	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

// Whole is the file-level graph of a whole repo: for every file, the files
// that use it and the files it uses. Build only keeps the edges around changed
// code; this one keeps them all, so the page can show any file's callers and
// callees. It is built on demand and holds only paths, not the parsed files.
type Whole struct {
	in  map[string][]match.FileEdge // by target: who uses it
	out map[string][]match.FileEdge // by source: what it uses
	N   int                         // edges
}

// BuildWhole resolves every import, re-export and call that lands on another
// file of the repo. An edge is a call when any call in the file lands there.
func BuildWhole(ix *symbols.Index) *Whole {
	set := map[[2]string]bool{} // value: is a call
	add := func(a, b string, call bool) {
		if a == "" || b == "" || a == b {
			return
		}
		k := [2]string{a, b}
		set[k] = set[k] || call
	}
	for _, p := range ix.Paths() {
		for _, t := range fileImportEdges(ix, p) {
			add(p, t, false)
		}
		for _, r := range ix.ResolveCalls(p) {
			if r.Found {
				add(p, r.To, true)
			}
		}
	}
	w := &Whole{in: map[string][]match.FileEdge{}, out: map[string][]match.FileEdge{}, N: len(set)}
	for k, call := range set {
		e := match.FileEdge{A: k[0], B: k[1], Call: call}
		w.out[k[0]] = append(w.out[k[0]], e)
		w.in[k[1]] = append(w.in[k[1]], e)
	}
	for _, m := range []map[string][]match.FileEdge{w.in, w.out} {
		for _, es := range m {
			sort.Slice(es, func(i, j int) bool {
				if es[i].Call != es[j].Call {
					return es[i].Call // calls first
				}
				if es[i].A != es[j].A {
					return es[i].A < es[j].A
				}
				return es[i].B < es[j].B
			})
		}
	}
	return w
}

func fileImportEdges(ix *symbols.Index, p string) []string {
	f, _ := ix.File(p)
	var out []string
	for _, im := range f.Imports {
		if t, kind := ix.ResolveModule(p, im.Module); kind == symbols.Internal {
			out = append(out, t)
		}
	}
	for _, ex := range f.Exports {
		if ex.Module == "" {
			continue
		}
		if t, kind := ix.ResolveModule(p, ex.Module); kind == symbols.Internal {
			out = append(out, t)
		}
	}
	return out
}

// Neighbour is a file next to another: a caller or a callee.
type Neighbour struct {
	Path string `json:"path"`
	Call bool   `json:"call"`
}

// Neighbours returns the files that use p and the files p uses.
func (w *Whole) Neighbours(p string) (callers, callees []Neighbour) {
	callers, callees = []Neighbour{}, []Neighbour{}
	for _, e := range w.in[p] {
		callers = append(callers, Neighbour{e.A, e.Call})
	}
	for _, e := range w.out[p] {
		callees = append(callees, Neighbour{e.B, e.Call})
	}
	return callers, callees
}
