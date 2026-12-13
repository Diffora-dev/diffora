package filegraph

import (
	"reflect"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
)

func TestWholeGraphHasEveryFilesCallersAndCallees(t *testing.T) {
	imp := func(mod string, names ...string) lang.Import {
		im := lang.Import{Module: mod}
		for _, n := range names {
			im.Specs = append(im.Specs, lang.Spec{Imported: n, Local: n})
		}
		return im
	}
	files := []lang.File{
		{Path: "src/a.ts", Imports: []lang.Import{imp("./b", "run"), imp("./c", "Thing")}, Calls: []lang.Call{{Callee: "run", Name: "run", Root: "run", Line: 3}}},
		{Path: "src/b.ts", Defs: []lang.Def{{Name: "run", Kind: "function", StartLine: 1, EndLine: 5}}},
		{Path: "src/c.ts", Defs: []lang.Def{{Name: "Thing", Kind: "class", StartLine: 1, EndLine: 5}}, Imports: []lang.Import{imp("./b", "run")}},
		{Path: "src/d.ts", Imports: []lang.Import{imp("./b", "run"), imp("lodash", "map")}},
	}
	ix := symbols.NewIndex(files, symbols.Workspace{}, nil)
	ix.SetFiles([]string{"src/a.ts", "src/b.ts", "src/c.ts", "src/d.ts"})
	w := BuildWhole(ix)

	callers, callees := w.Neighbours("src/b.ts")
	if want := []Neighbour{{"src/a.ts", true}, {"src/c.ts", false}, {"src/d.ts", false}}; !reflect.DeepEqual(callers, want) {
		t.Errorf("callers of b: %v, want %v (a calls it, the others only import it)", callers, want)
	}
	if len(callees) != 0 {
		t.Errorf("b uses nothing in the repo: %v", callees)
	}
	_, callees = w.Neighbours("src/a.ts")
	if want := []Neighbour{{"src/b.ts", true}, {"src/c.ts", false}}; !reflect.DeepEqual(callees, want) {
		t.Errorf("callees of a: %v, want %v", callees, want)
	}
	// A package outside the repo is not an edge; a file nobody knows has empty (not nil) lists.
	callers, callees = w.Neighbours("src/d.ts")
	if len(callers) != 0 || len(callees) != 1 || callees[0].Path != "src/b.ts" {
		t.Errorf("d: callers %v callees %v", callers, callees)
	}
	if c, e := w.Neighbours("nope.ts"); c == nil || e == nil || len(c)+len(e) != 0 {
		t.Errorf("unknown file: %v %v", c, e)
	}
}
