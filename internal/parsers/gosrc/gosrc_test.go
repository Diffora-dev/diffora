//go:build !notreesitter

package gosrc

import (
	"reflect"
	"sort"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

const sample = `package svc

import (
	"fmt"
	util "github.com/acme/app/pkg/util"
	_ "embed"
	. "strings"
	"github.com/acme/app/internal/store"
	"gopkg.in/yaml.v3"
	"github.com/acme/app/v2"
)

const Max, Min = 3, 1
var Default = store.New()

type Server struct{ s *store.Store }
type Doer interface{ Do() }

func (s *Server) Handle(x int) error {
	fmt.Println(util.Fmt(x))
	go func() { store.Open() }()
	return s.s.Get(x).Err()
}

func Top() { var _ store.Store; helper(); yaml.Marshal(nil) }
`

func parse(t *testing.T) lang.File {
	t.Helper()
	f, err := New().Parse("svc/svc.go", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if f.HasError {
		t.Fatalf("syntax errors: %v", f.ErrorSpots)
	}
	return f
}

func TestHandlesAndPackage(t *testing.T) {
	if !New().Handles("a/b.go") || New().Handles("a/b.gox") || New().Handles("go.mod") {
		t.Fatal("Handles is wrong")
	}
	if f := parse(t); f.Package != "svc" {
		t.Fatalf("package %q", f.Package)
	}
}

func TestImportNames(t *testing.T) {
	type im struct {
		Module string
		Specs  []lang.Spec
	}
	var got []im
	for _, i := range parse(t).Imports {
		got = append(got, im{i.Module, i.Specs})
	}
	want := []im{
		{"fmt", []lang.Spec{{Imported: "*", Local: "fmt"}}},
		{"github.com/acme/app/pkg/util", []lang.Spec{{Imported: "*", Local: "util"}}},
		{"embed", nil},   // blank import: side effects only
		{"strings", nil}, // dot import: names come in unqualified
		{"github.com/acme/app/internal/store", []lang.Spec{{Imported: "*", Local: "store"}}},
		{"gopkg.in/yaml.v3", []lang.Spec{{Imported: "*", Local: "yaml"}}},
		{"github.com/acme/app/v2", []lang.Spec{{Imported: "*", Local: "app"}}},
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
	want := []string{"class:Server", "const:Default", "const:Max", "const:Min", "function:Top", "method:Server.Handle", "type:Doer"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("defs: got %v want %v", got, want)
	}
}

func TestLocalTypesAreNotPackageDefs(t *testing.T) {
	f, err := New().Parse("a.go", []byte(`package a

type (
	Top  struct{}
	Also = int
)

func F() {
	type inFunc struct{}
	type aliasInFunc = int
}

func (Top) M() { type inMethod int }

var v = func() { type inClosure int }
`))
	if err != nil || f.HasError {
		t.Fatalf("parse: %v %v", err, f.ErrorSpots)
	}
	var got []string
	for _, d := range f.Defs {
		got = append(got, d.Name)
	}
	sort.Strings(got)
	if want := []string{"Also", "F", "Top", "Top.M", "v"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("defs: got %v want %v", got, want)
	}
}

func TestCalls(t *testing.T) {
	type c struct{ Callee, Name, Root, In string }
	var got []c
	for _, x := range parse(t).Calls {
		got = append(got, c{x.Callee, x.Name, x.Root, x.In})
	}
	want := []c{
		{"store.New", "New", "store", ""},
		{"fmt.Println", "Println", "fmt", "Server.Handle"},
		{"util.Fmt", "Fmt", "util", "Server.Handle"},
		{"store.Open", "Open", "store", "Server.Handle"}, // inside a closure: still Handle's
		{"s.s.Get", "Get", "s", "Server.Handle"},         // .Err() on the result is skipped
		{"helper", "helper", "helper", "Top"},
		{"yaml.Marshal", "Marshal", "yaml", "Top"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("calls:\n got %+v\nwant %+v", got, want)
	}
}

func TestCalleeInParensKeepsItsRoot(t *testing.T) {
	f, err := New().Parse("a.go", []byte("package a\nfunc f() { (a.b()).c(); (foo())(); a.b().c() }\n"))
	if err != nil || f.HasError {
		t.Fatalf("%v %v", err, f.ErrorSpots)
	}
	var got []string
	for _, c := range f.Calls {
		got = append(got, c.Callee+" name="+c.Name+" root="+c.Root)
	}
	want := []string{"(a.b()).c name=c root=a", "a.b name=b root=a", "(foo()) name= root=foo", "foo name=foo root=foo", "a.b name=b root=a"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("calls:\n got %q\nwant %q", got, want)
	}
}

func TestRefsIncludeTypesAndValues(t *testing.T) {
	var got []string
	for _, r := range parse(t).Refs {
		got = append(got, r.Name+"@"+r.In)
	}
	sort.Strings(got)
	want := []string{"fmt@Server.Handle", "s@Server.Handle", "store@", "store@", "store@Server.Handle", "store@Top", "util@Server.Handle", "yaml@Top"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("refs: got %v want %v", got, want)
	}
}

func TestRefsExact(t *testing.T) {
	want := []lang.Ref{
		{Name: "store", Line: 14}, {Name: "store", Line: 16},
		{Name: "fmt", Line: 20, In: "Server.Handle"}, {Name: "util", Line: 20, In: "Server.Handle"},
		{Name: "store", Line: 21, In: "Server.Handle"},
		{Name: "s", Line: 22, In: "Server.Handle"},
		{Name: "store", Line: 25, In: "Top"}, {Name: "yaml", Line: 25, In: "Top"},
	}
	if got := parse(t).Refs; !reflect.DeepEqual(got, want) {
		t.Fatalf("refs:\n got %+v\nwant %+v", got, want)
	}
}

func TestGuessName(t *testing.T) {
	for in, want := range map[string]string{
		"fmt": "fmt", "gopkg.in/yaml.v3": "yaml", "github.com/a/b/v2": "b", "github.com/a/b": "b", "github.com/a/v": "v",
	} {
		if got := guessName(in); got != want {
			t.Errorf("guessName(%q) = %q, want %q", in, got, want)
		}
	}
}
