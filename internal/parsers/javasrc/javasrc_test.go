//go:build !notreesitter

package javasrc

import (
	"reflect"
	"sort"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

const sample = `package com.foo.bar;

import java.util.List;
import static com.foo.Util.helper;
import com.foo.model.*;
import com.foo.Baz;

public class Outer extends Base implements I {
    private final Baz baz = new Baz();
    public Outer() { super(); }
    public int run(List<Item> xs) {
        helper(1);
        Util.go().again();
        return baz.value() + Baz.make(2);
    }
    static class Inner { void deep() { new Baz(); } }
}
interface I { void f(); }
enum E { A, B }
record R(int x) { }
`

func parse(t *testing.T) lang.File {
	t.Helper()
	f, err := New().Parse("src/main/java/com/foo/bar/Outer.java", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if f.HasError {
		t.Fatalf("syntax errors: %v", f.ErrorSpots)
	}
	return f
}

func TestHandlesAndPackage(t *testing.T) {
	if !New().Handles("a/B.java") || New().Handles("a/B.kt") {
		t.Fatal("Handles is wrong")
	}
	if f := parse(t); f.Package != "com.foo.bar" {
		t.Fatalf("package %q", f.Package)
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
		{"java.util.List", []lang.Spec{{Imported: "List", Local: "List"}}},
		{"com.foo.Util", []lang.Spec{{Imported: "helper", Local: "helper"}}},
		{"com.foo.model.*", nil},
		{"com.foo.Baz", []lang.Spec{{Imported: "Baz", Local: "Baz"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("imports:\n got %+v\nwant %+v", got, want)
	}
}

func TestDefs(t *testing.T) {
	var got []string
	for _, d := range parse(t).Defs {
		got = append(got, d.Kind+":"+d.Name)
	}
	sort.Strings(got)
	want := []string{"class:E", "class:Outer", "class:Outer.Inner", "class:R", "method:I.f", "method:Outer.Inner.deep", "method:Outer.Outer", "method:Outer.run", "type:I"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("defs: got %v want %v", got, want)
	}
}

func TestCalls(t *testing.T) {
	type c struct{ Callee, Root, In string }
	var got []c
	for _, x := range parse(t).Calls {
		got = append(got, c{x.Callee, x.Root, x.In})
	}
	want := []c{
		{"Baz", "Baz", ""},                // field initializer: new Baz()
		{"helper", "helper", "Outer.run"}, // no receiver: root is the name, so a static import matches
		{"Util.go", "Util", "Outer.run"},  // .again() on its result is skipped
		{"baz.value", "baz", "Outer.run"}, // a field: cannot be traced without types
		{"Baz.make", "Baz", "Outer.run"},
		{"Baz", "Baz", "Outer.Inner.deep"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("calls:\n got %+v\nwant %+v", got, want)
	}
}

func TestRefsCoverTypesAndSkipNames(t *testing.T) {
	var got []string
	for _, r := range parse(t).Refs {
		got = append(got, r.Name+"@"+r.In)
	}
	sort.Strings(got)
	// The field type Baz and `new Baz()` in the initializer (In ""), the List
	// parameter type, and the Baz receiver and constructor call. `helper(1)` is
	// a call name, not a mention.
	want := []string{"Baz@", "Baz@", "Baz@Outer.Inner.deep", "Baz@Outer.run", "List@Outer.run"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("refs: got %v want %v", got, want)
	}
}

func TestRefsExact(t *testing.T) {
	want := []lang.Ref{
		{Name: "Baz", Line: 9}, {Name: "Baz", Line: 9},
		{Name: "List", Line: 11, In: "Outer.run"},
		{Name: "Baz", Line: 14, In: "Outer.run"},
		{Name: "Baz", Line: 16, In: "Outer.Inner.deep"},
	}
	if got := parse(t).Refs; !reflect.DeepEqual(got, want) {
		t.Fatalf("refs:\n got %+v\nwant %+v", got, want)
	}
}

func TestCallsOnAResultAreSkipped(t *testing.T) {
	src := `import com.foo.Foo;
class A { void run() { Foo.make().bar(); Foo.make().a.bar(); ((Foo) x).bar(); ((Foo) Foo.make()).bar(); } }
`
	f, err := New().Parse("A.java", []byte(src))
	if err != nil || f.HasError {
		t.Fatalf("%v %v", err, f.ErrorSpots)
	}
	var got []string
	for _, c := range f.Calls {
		got = append(got, c.Callee+" root="+c.Root)
	}
	want := []string{"Foo.make root=Foo", "Foo.make root=Foo", "((Foo) x).bar root=x", "((Foo) Foo.make()).bar root=Foo", "Foo.make root=Foo"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("calls:\n got %q\nwant %q", got, want)
	}
}
