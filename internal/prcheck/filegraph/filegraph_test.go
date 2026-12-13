package filegraph

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

func index() *symbols.Index {
	files := []lang.File{
		{Path: "src/a.ts", Imports: []lang.Import{{Module: "./b"}, {Module: "react"}}},
		{Path: "src/b.ts"},
		{Path: "src/c.ts", Imports: []lang.Import{{Module: "./d"}}},
		{Path: "src/d.ts"},
		{Path: "src/index.ts", Exports: []lang.Export{{Name: "*", Module: "./b"}}},
		{Path: "src/b.test.ts", Imports: []lang.Import{{Module: "./b"}}},
	}
	return symbols.NewIndex(files, symbols.Workspace{}, nil)
}

func edges(es []match.FileEdge) []string {
	var out []string
	for _, e := range es {
		s := e.A + ">" + e.B
		if e.Call {
			s += "!"
		}
		out = append(out, s)
	}
	return out
}

func TestBuildImportsAroundChangedCode(t *testing.T) {
	got := Build(Input{Index: index(), Changes: []repo.Change{{Path: "src/b.ts", Status: "M"}}})
	// a imports b, index re-exports b, the test imports b. c to d does not touch changed code, and "react" is not a repo file.
	want := []string{"src/a.ts>src/b.ts", "src/b.test.ts>src/b.ts", "src/index.ts>src/b.ts"}
	if !reflect.DeepEqual(edges(got), want) {
		t.Fatalf("got %v, want %v", edges(got), want)
	}
}

func TestBuildTestAndDeletedAreNotChangedCode(t *testing.T) {
	got := Build(Input{Index: index(), Changes: []repo.Change{
		{Path: "src/b.test.ts", Status: "M", Test: true},
		{Path: "src/d.ts", Status: "D"},
	}})
	if len(got) != 0 {
		t.Fatalf("a changed test and a deleted file draw nothing on their own, got %v", edges(got))
	}
}

func TestBuildTracedCalls(t *testing.T) {
	why := []match.Why{
		{Kind: "caller", File: "src/b.ts", Other: "src/c.ts"},     // c calls changed b
		{Kind: "callee", File: "src/b.ts", Other: "src/d.ts"},     // changed b calls d
		{Kind: "callee", File: "src/b.ts", Other: "elsewhere.ts"}, // not a repo file
		{Kind: "package", File: "src/b.ts", Other: "stripe"},
	}
	got := Build(Input{Index: index(), Changes: []repo.Change{{Path: "src/b.ts", Status: "M"}},
		Edges: []match.Edge{{Why: why[:2]}}, Unlisted: []match.Lit{{Why: why[2:]}}})
	want := []string{"src/a.ts>src/b.ts", "src/b.test.ts>src/b.ts", "src/b.ts>src/d.ts!", "src/c.ts>src/b.ts!", "src/index.ts>src/b.ts"}
	if !reflect.DeepEqual(edges(got), want) {
		t.Fatalf("got %v, want %v", edges(got), want)
	}
}

func TestBuildCallMarksAnImportEdge(t *testing.T) {
	got := Build(Input{Index: index(), Changes: []repo.Change{{Path: "src/b.ts", Status: "M"}},
		Edges: []match.Edge{{Why: []match.Why{{Kind: "caller", File: "src/b.ts", Other: "src/a.ts"}}}}})
	if e := edges(got)[0]; e != "src/a.ts>src/b.ts!" {
		t.Fatalf("an import that is also a traced call keeps one edge marked as a call, got %s", e)
	}
}

func TestPathsChangedFirstThenGraph(t *testing.T) {
	got := Paths(
		[]match.FileEdge{{A: "z.ts", B: "m.ts"}, {A: "a.ts", B: "m.ts"}},
		[]repo.Change{{Path: "m.ts", Status: "M"}, {Path: "gone.ts", Status: "D"}, {Path: "b.ts", Status: "A"}})
	want := []string{"b.ts", "m.ts", "a.ts", "z.ts"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestTextsSkipsBinaryAndOversize(t *testing.T) {
	big := []byte(strings.Repeat("x", MaxFile+1))
	got := Texts([]string{"a", "bin", "big", "missing", "bad"}, map[string][]byte{
		"a": []byte("hi\n"), "bin": {'a', 0, 'b'}, "big": big, "bad": {0xff, 'o', 'k'},
	})
	if got["a"] != "hi\n" || got["bad"] != "�ok" || len(got) != 2 {
		t.Fatalf("got %q", got)
	}
}

func TestTextsTotalCapKeepsEarlierFiles(t *testing.T) {
	chunk := []byte(strings.Repeat("y", MaxFile))
	var order []string
	blobs := map[string][]byte{}
	for _, n := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		order = append(order, n)
		blobs[n] = chunk
	}
	got := Texts(order, blobs)
	if len(got) != 8 || got["1"] == "" || got["9"] != "" {
		t.Fatalf("want the first 8 MiB kept and the 9th dropped, got %d files", len(got))
	}
}
