// Package filegraph builds the file-level graph the page draws around a
// changed file: which files import it or call into it, and which it uses. It
// also picks the file texts the page embeds so a file can be read in full.
package filegraph

import (
	"bytes"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

// Limits on what the page embeds. A page with every file would be huge and the
// far files are not what a reviewer is reading.
const (
	MaxFile  = 1 << 20 // one file's text
	MaxTotal = 8 << 20 // all embedded text
)

// Input is what Build reads.
type Input struct {
	Index   *symbols.Index
	Changes []repo.Change
	// Edges carry the traced reasons (Why) for each line of the station file.
	Edges []match.Edge
	// Unlisted are traced crossings the station file has no line for.
	Unlisted []match.Lit
}

// Build returns the edges that touch changed code, a to b meaning a uses b:
//   - an import or re-export whose importer or target is a changed code file;
//   - a traced call: caller to the changed definition's file, and a changed
//     file to the file it calls (Call is set), and a traced import.
//
// Deleted files and test files are not "changed code" here, so a test shows
// only through an edge to changed code. Output is sorted.
func Build(in Input) []match.FileEdge {
	code := map[string]bool{}
	for _, c := range in.Changes {
		if c.Status == "D" || c.Test {
			continue
		}
		if _, parsed := in.Index.File(c.Path); parsed {
			code[c.Path] = true
		}
	}
	type key struct{ a, b string }
	set := map[key]*match.FileEdge{}
	add := func(a, b string, call bool) {
		if a == "" || b == "" || a == b {
			return
		}
		k := key{a, b}
		if e, ok := set[k]; ok {
			e.Call = e.Call || call
			return
		}
		set[k] = &match.FileEdge{A: a, B: b, Call: call}
	}
	known := func(p string) bool {
		if _, ok := in.Index.File(p); ok {
			return true
		}
		return in.Index.IsAsset(p)
	}

	for _, p := range in.Index.Paths() {
		f, _ := in.Index.File(p)
		for _, im := range f.Imports {
			if t, kind := in.Index.ResolveModule(p, im.Module); kind == symbols.Internal && (code[p] || code[t]) {
				add(p, t, false)
			}
		}
		for _, ex := range f.Exports {
			if ex.Module == "" {
				continue
			}
			if t, kind := in.Index.ResolveModule(p, ex.Module); kind == symbols.Internal && (code[p] || code[t]) {
				add(p, t, false)
			}
		}
	}

	why := func(ws []match.Why) {
		for _, w := range ws {
			switch w.Kind {
			case "caller":
				add(w.Other, w.File, true)
			case "callee":
				if known(w.Other) {
					add(w.File, w.Other, true)
				}
			case "import":
				if known(w.Other) {
					add(w.File, w.Other, false)
				}
			}
		}
	}
	for _, e := range in.Edges {
		why(e.Why)
	}
	for _, l := range in.Unlisted {
		why(l.Why)
	}

	out := make([]match.FileEdge, 0, len(set))
	for _, e := range set {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].A != out[j].A {
			return out[i].A < out[j].A
		}
		return out[i].B < out[j].B
	})
	return out
}

// Paths lists the files whose text the page should embed: every changed file
// that still exists (so each can be read in full) and every file in the graph.
// Changed files come first, so a size cap drops far files before changed ones.
func Paths(edges []match.FileEdge, changes []repo.Change) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	var changed []string
	for _, c := range changes {
		if c.Status != "D" {
			changed = append(changed, c.Path)
		}
	}
	sort.Strings(changed)
	for _, p := range changed {
		add(p)
	}
	var rest []string
	for _, e := range edges {
		rest = append(rest, e.A, e.B)
	}
	sort.Strings(rest)
	for _, p := range rest {
		add(p)
	}
	return out
}

// Texts turns file contents into the strings the page embeds, taking files in
// the given order. Binary files, files over MaxFile, and files past MaxTotal
// are left out (the page then says the full text is not available).
func Texts(order []string, blobs map[string][]byte) map[string]string {
	out := map[string]string{}
	total := 0
	for _, p := range order {
		b, ok := blobs[p]
		if !ok || len(b) > MaxFile || bytes.IndexByte(b, 0) >= 0 {
			continue
		}
		if total+len(b) > MaxTotal {
			continue
		}
		total += len(b)
		s := string(b)
		if !utf8.ValidString(s) {
			s = strings.ToValidUTF8(s, "�")
		}
		out[p] = s
	}
	return out
}
