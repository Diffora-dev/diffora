//go:build !notreesitter

package pysrc

import (
	"reflect"
	"sort"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

const sample = `import os, a.b.c as d
import x.y
from . import z
from ..pkg.mod import f as g, h
from m import *
X = 1
Y: int = 2

@dec
async def top(a):
    return util.run(a).go() + g(1)

class C(B):
    attr = 3
    def meth(self):
        helper(1)
        def inner():
            pass
        return d.thing(z)

    class Inner:
        def deep(self):
            pass

def plain():
    g(x=h)
`

func parse(t *testing.T) lang.File {
	t.Helper()
	f, err := New().Parse("pkg/sample.py", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if f.HasError {
		t.Fatalf("syntax errors: %v", f.ErrorSpots)
	}
	return f
}

func TestHandles(t *testing.T) {
	p := New()
	if !p.Handles("a/b.py") || p.Handles("a/b.pyc") || p.Handles("a/b.ts") {
		t.Fatal("Handles is wrong")
	}
}

func TestImports(t *testing.T) {
	f := parse(t)
	type im struct {
		Module string
		Specs  []lang.Spec
	}
	var got []im
	for _, i := range f.Imports {
		got = append(got, im{i.Module, i.Specs})
	}
	want := []im{
		{"os", []lang.Spec{{Imported: "*", Local: "os"}}},
		{"a.b.c", []lang.Spec{{Imported: "*", Local: "d"}}},
		{"x.y", []lang.Spec{{Imported: "*", Local: "x"}}},
		{".", []lang.Spec{{Imported: "z", Local: "z"}}},
		{"..pkg.mod", []lang.Spec{{Imported: "f", Local: "g"}, {Imported: "h", Local: "h"}}},
		{"m", nil},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("imports:\n got %+v\nwant %+v", got, want)
	}
}

func TestParenthesizedAndNestedImports(t *testing.T) {
	const src = `from m import (
    a,
    b as c,
)

if TYPE_CHECKING:
    from p.q import R

def f():
    import lazy.mod
    return lazy.mod.x()
`
	f, err := New().Parse("pkg/nested.py", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []lang.Import{
		{Module: "m", Line: 1, EndLine: 4, Specs: []lang.Spec{{Imported: "a", Local: "a"}, {Imported: "b", Local: "c"}}},
		{Module: "p.q", Line: 7, EndLine: 7, Specs: []lang.Spec{{Imported: "R", Local: "R"}}, Types: []string{"R"}, TypeOnly: true},
		{Module: "lazy.mod", Line: 10, EndLine: 10, Specs: []lang.Spec{{Imported: "*", Local: "lazy"}}},
	}
	if !reflect.DeepEqual(f.Imports, want) {
		t.Errorf("imports:\n got %+v\nwant %+v", f.Imports, want)
	}
	if len(f.Calls) != 1 || f.Calls[0].Callee != "lazy.mod.x" || f.Calls[0].In != "f" {
		t.Errorf("want one call to lazy.mod.x in f, got %+v", f.Calls)
	}
}

func TestFromImportsAreReExports(t *testing.T) {
	f := parse(t)
	var got []string
	for _, e := range f.Exports {
		got = append(got, e.Name+"<-"+e.Original+"@"+e.Module)
	}
	want := []string{"z<-z@.", "g<-f@..pkg.mod", "h<-h@..pkg.mod", "*<-*@m"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("exports: got %v want %v", got, want)
	}
}

func TestDefs(t *testing.T) {
	f := parse(t)
	var got []string
	for _, d := range f.Defs {
		got = append(got, d.Kind+":"+d.Name)
	}
	sort.Strings(got)
	want := []string{"class:C", "class:C.Inner", "const:X", "const:Y", "function:plain", "function:top", "method:C.Inner.deep", "method:C.meth"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("defs: got %v want %v", got, want)
	}
}

func TestCalls(t *testing.T) {
	f := parse(t)
	type c struct{ Callee, Name, Root, In string }
	var got []c
	for _, x := range f.Calls {
		got = append(got, c{x.Callee, x.Name, x.Root, x.In})
	}
	want := []c{
		{"util.run", "run", "util", "top"}, // the .go() on its result is skipped
		{"g", "g", "g", "top"},
		{"helper", "helper", "helper", "C.meth"},
		{"d.thing", "thing", "d", "C.meth"},
		{"g", "g", "g", "plain"},
	}
	// "dec" is a decorator without a call, so it is not listed.
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("calls:\n got %+v\nwant %+v", got, want)
	}
}

func TestRefsSkipImportsAttributesAndKeywordNames(t *testing.T) {
	f := parse(t)
	var got []string
	for _, r := range f.Refs {
		got = append(got, r.Name+"@"+r.In)
	}
	// g is called in top and plain; z is passed in C.meth; h is passed in plain.
	// `d.thing` mentions d. `util` is not imported, so it is not a ref.
	want := []string{"g@top", "d@C.meth", "z@C.meth", "g@plain", "h@plain"}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("refs: got %v want %v", got, want)
	}
}

func TestNestedFunctionBelongsToOuterDef(t *testing.T) {
	const src = `import stripe

def retry(fn):
    def wrapper():
        stripe.charge()
        def again():
            stripe.refund()
    return wrapper

class C:
    def meth(self):
        def inner():
            stripe.void()

def factory():
    class Local:
        def run(self):
            def step():
                stripe.capture()
`
	f, err := New().Parse("pkg/nested.py", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var calls, refs []string
	for _, c := range f.Calls {
		calls = append(calls, c.Name+"@"+c.In)
	}
	for _, r := range f.Refs {
		refs = append(refs, r.Name+"@"+r.In)
	}
	want := []string{"charge@retry", "refund@retry", "void@C.meth", "capture@Local.run"}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("calls: got %v want %v", calls, want)
	}
	want = []string{"stripe@retry", "stripe@retry", "stripe@C.meth", "stripe@Local.run"}
	if !reflect.DeepEqual(refs, want) {
		t.Errorf("refs: got %v want %v", refs, want)
	}
}

func TestRefsExact(t *testing.T) {
	want := []lang.Ref{
		{Name: "g", Line: 11, In: "top"},
		{Name: "d", Member: "thing", Line: 19, In: "C.meth"}, {Name: "z", Line: 19, In: "C.meth"},
		{Name: "g", Line: 26, In: "plain"}, {Name: "h", Line: 26, In: "plain"},
	}
	if got := parse(t).Refs; !reflect.DeepEqual(got, want) {
		t.Fatalf("refs:\n got %+v\nwant %+v", got, want)
	}
}

func TestSyntaxErrorsAreReported(t *testing.T) {
	f, err := New().Parse("bad.py", []byte("def broken(:\n  pass\n"))
	if err != nil || !f.HasError {
		t.Fatalf("expected the syntax error to be flagged, got %+v %v", f, err)
	}
}
