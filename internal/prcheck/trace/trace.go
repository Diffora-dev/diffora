// Package trace follows a PR's changed lines through the code to the lines of
// the map they cross. A changed line is placed in its enclosing definition;
// the places that use that definition (callers) and the things it uses
// (callees) are followed one hop, and only the lines between stations that
// those uses cross are lit.
package trace

import (
	"sort"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

// maxWhy is how many reasons are kept per lit line.
const maxWhy = 5

// maxLines caps how many lines of one changed range are looked at.
const maxLines = 20000

// Input is what a trace needs.
type Input struct {
	Index   *symbols.Index
	Changed map[string][]repo.Range          // changed lines per file, new version
	Outside func(file, spec string) []string // ids of the outside stations a package belongs to
	Trivial func(file string, line int) bool // blank, comment or directive lines; may be nil
}

// Output is the result of a trace.
type Output struct {
	Lits         []match.Lit
	Untraced     []match.Why   // uses in changed code that could not be followed
	Unattributed int           // changed ranges with lines outside any definition or import
	Loose        []match.Loose // those lines, as runs, so they can be looked at
	Covers       []match.Cover // each changed function and the tests that reference it
}

type pair struct{ from, to string }

type acc struct {
	order []pair
	lits  map[pair]*match.Lit
	seen  map[pair]map[string]bool
}

func (a *acc) add(from, to string, w match.Why) {
	if from == "" || to == "" || from == to {
		return
	}
	k := pair{from, to}
	l := a.lits[k]
	if l == nil {
		l = &match.Lit{From: from, To: to}
		a.lits[k] = l
		a.seen[k] = map[string]bool{}
		a.order = append(a.order, k)
	}
	id := w.Kind + "\x00" + w.Other + "\x00" + w.Symbol + "\x00" + w.Def + "\x00" + w.File
	if a.seen[k][id] {
		return
	}
	a.seen[k][id] = true
	l.Total++
	if len(l.Why) < maxWhy {
		l.Why = append(l.Why, w)
	}
}

type site struct {
	file   string
	line   int
	symbol string
}

type defKey struct{ file, def string }

// Run traces the changed lines.
func Run(in Input) Output {
	ix := in.Index
	var out Output
	a := &acc{lits: map[pair]*match.Lit{}, seen: map[pair]map[string]bool{}}

	// who uses what: callers[(file, definition)] = the places that use it
	callers := map[defKey][]site{}
	resolved := map[string][]symbols.Resolved{}
	resolve := func(p string) []symbols.Resolved {
		if r, ok := resolved[p]; ok {
			return r
		}
		r := append(ix.ResolveCalls(p), ix.ResolveRefs(p)...)
		resolved[p] = r
		return r
	}
	paths := ix.Paths()
	sort.Strings(paths)
	for _, p := range paths {
		if symbols.IsTest(p) || ix.Owner(p) == "" {
			continue
		}
		for _, r := range resolve(p) {
			if r.Found {
				k := defKey{r.To, r.Def.Name}
				callers[k] = append(callers[k], site{p, r.Call.Line, r.Symbol})
			}
		}
	}

	// which test files reference which definitions
	tested := map[defKey][]string{}
	for _, p := range paths {
		if !symbols.IsTest(p) {
			continue
		}
		seen := map[defKey]bool{}
		for _, r := range resolve(p) {
			k := defKey{r.To, r.Def.Name}
			if r.Found && !seen[k] {
				seen[k] = true
				tested[k] = append(tested[k], p)
			}
		}
	}

	changedFiles := make([]string, 0, len(in.Changed))
	for f := range in.Changed {
		changedFiles = append(changedFiles, f)
	}
	sort.Strings(changedFiles)

	for _, file := range changedFiles {
		f, ok := ix.File(file)
		if !ok || symbols.IsTest(file) {
			continue
		}
		S := ix.Owner(file)
		if S == "" {
			continue
		}
		defs := map[string]int{}      // changed definition -> first changed line in it
		extent := map[string][2]int{} // changed definition -> its first and last line
		changedIn := map[int]bool{}   // changed lines that sit inside a definition
		for _, r := range in.Changed[file] {
			runStart := 0
			flush := func(to int) {
				if runStart > 0 {
					out.Loose = append(out.Loose, match.Loose{File: file, Start: runStart, End: to})
					runStart = 0
				}
			}
			hasLoose := false
			end := r.End
			if end-r.Start > maxLines {
				end = r.Start + maxLines
			}
			for l := r.Start; l <= end; l++ {
				if in.Trivial != nil && in.Trivial(file, l) {
					flush(l - 1)
					continue
				}
				if d, ok := innermost(f, l); ok {
					flush(l - 1)
					changedIn[l] = true
					if first, seen := defs[d.Name]; !seen || l < first {
						defs[d.Name] = l
					}
					extent[d.Name] = [2]int{d.StartLine, d.EndLine}
					continue
				}
				if !coveredByImport(f, l, S, file, ix, in.Outside, a) {
					hasLoose = true
					if runStart == 0 {
						runStart = l
					}
				} else {
					flush(l - 1)
				}
			}
			flush(end)
			if hasLoose {
				out.Unattributed++
			}
		}

		names := make([]string, 0, len(defs))
		for n := range defs {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, name := range names {
			line := defs[name]
			// callers: who uses this definition (or its class)
			keys := []string{name}
			if i := indexDot(name); i > 0 {
				keys = append(keys, name[:i])
			}
			cov := match.Cover{File: file, Def: name, Line: line, Start: extent[name][0], End: extent[name][1]}
			for _, k := range keys {
				cov.Tests = append(cov.Tests, tested[defKey{file, k}]...)
			}
			sort.Strings(cov.Tests)
			cov.Tests = uniq(cov.Tests)
			if len(cov.Tests) == 0 {
				// A private helper is exercised by the tests of the function that calls it.
				for _, via := range sameFileCallers(f, name) {
					var ts []string
					vk := []string{via}
					if i := indexDot(via); i > 0 {
						vk = append(vk, via[:i])
					}
					for _, k := range vk {
						ts = append(ts, tested[defKey{file, k}]...)
					}
					if len(ts) > 0 {
						cov.Via = append(cov.Via, via)
						cov.Tests = append(cov.Tests, ts...)
					}
				}
				sort.Strings(cov.Tests)
				cov.Tests = uniq(cov.Tests)
			}
			out.Covers = append(out.Covers, cov)
			for _, k := range keys {
				for _, s := range callers[defKey{file, k}] {
					X := ix.Owner(s.file)
					a.add(X, S, match.Why{Kind: "caller", Def: name, File: file, Line: line, Other: s.file, OtherLine: s.line, Symbol: s.symbol})
				}
			}
			// callees: what this definition uses
			for _, r := range resolve(file) {
				if !inDef(r.Call.In, name) || !touched(changedIn, r.Call.Line, r.Call.EndLine) {
					continue
				}
				switch {
				case r.Kind == symbols.External:
					for _, o := range in.Outside(file, r.Module) {
						a.add(S, o, match.Why{Kind: "package", Def: name, File: file, Line: line, Other: r.Module, OtherLine: r.Call.Line, Symbol: r.Symbol})
					}
				case r.Found:
					a.add(S, ix.Owner(r.To), match.Why{Kind: "callee", Def: name, File: file, Line: line, Other: r.To, OtherLine: r.Def.StartLine, Symbol: r.Symbol})
				default:
					out.Untraced = append(out.Untraced, match.Why{Kind: "untraced", Def: name, File: file, Line: r.Call.Line, Other: r.Module, Symbol: r.Symbol})
				}
			}
		}
	}

	for _, k := range a.order {
		out.Lits = append(out.Lits, *a.lits[k])
	}
	return out
}

// innermost returns the smallest definition that contains line l.
func innermost(f *lang.File, l int) (lang.Def, bool) {
	best := -1
	for i, d := range f.Defs {
		if l < d.StartLine || l > d.EndLine {
			continue
		}
		if best < 0 || d.EndLine-d.StartLine < f.Defs[best].EndLine-f.Defs[best].StartLine {
			best = i
		}
	}
	if best < 0 {
		return lang.Def{}, false
	}
	return f.Defs[best], true
}

// coveredByImport handles a changed line outside every definition: an import
// or a re-export. It lights the line from this station to the one the module
// belongs to, and reports whether the line was one of those.
func coveredByImport(f *lang.File, l int, S, file string, ix *symbols.Index, outside func(string, string) []string, a *acc) bool {
	covered := false
	hit := func(module string, line int) {
		covered = true
		target, kind := ix.ResolveModule(file, module)
		switch kind {
		case symbols.Internal:
			a.add(S, ix.Owner(target), match.Why{Kind: "import", File: file, Line: l, Other: target, Symbol: module})
		case symbols.External:
			for _, o := range outside(file, module) {
				a.add(S, o, match.Why{Kind: "package", File: file, Line: l, Other: module, OtherLine: line, Symbol: module})
			}
		}
	}
	for _, im := range f.Imports {
		end := im.EndLine
		if end < im.Line {
			end = im.Line
		}
		if l >= im.Line && l <= end {
			hit(im.Module, im.Line)
		}
	}
	for _, e := range f.Exports {
		if e.Module == "" {
			continue
		}
		last := e.EndLine
		if last < e.Line {
			last = e.Line
		}
		if l >= e.Line && l <= last {
			hit(e.Module, e.Line)
		}
	}
	return covered
}

// callSpan is how many lines of a call, counted from its first, can hold a changed
// argument. A long callback passed to a call is not part of the call itself.
const callSpan = 3

// touched reports whether a changed line is on the call: its first line, or one of
// the next few when the arguments run over several lines.
func touched(changed map[int]bool, line, end int) bool {
	if end < line {
		end = line
	}
	if end > line+callSpan {
		end = line + callSpan
	}
	for l := line; l <= end; l++ {
		if changed[l] {
			return true
		}
	}
	return false
}

func inDef(in, name string) bool {
	if in == name {
		return true
	}
	// a class matches the calls in its methods
	return len(in) > len(name) && in[:len(name)] == name && in[len(name)] == '.'
}

func indexDot(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			return i
		}
	}
	return -1
}

func uniq(s []string) []string {
	out := s[:0]
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// sameFileCallers lists the definitions in f that call the definition def in
// the same file, found by name. One hop; recursion is ignored.
func sameFileCallers(f *lang.File, def string) []string {
	base := def
	if i := lastDot(def); i >= 0 {
		base = def[i+1:]
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range f.Calls {
		if c.In == "" || c.In == def || seen[c.In] {
			continue
		}
		if c.Name == base || c.Root == def {
			seen[c.In] = true
			out = append(out, c.In)
		}
	}
	sort.Strings(out)
	return out
}

func lastDot(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' {
			return i
		}
	}
	return -1
}
