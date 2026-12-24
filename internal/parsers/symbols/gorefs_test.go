//go:build !notreesitter

package symbols

import (
	"reflect"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/gosrc"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

func goRefs(t *testing.T, main string) (refs, calls []string) {
	t.Helper()
	var files []lang.File
	for _, s := range []struct{ path, src string }{
		{"lib/go-yaml/yaml.go", "package yaml\n\ntype Node struct{}\n\nvar Default = Node{}\n\nfunc New() Node { return Node{} }\n"},
		{"lib/store/store.go", "package store\n\ntype Store struct{}\n"},
		{"other/go-yaml/yaml.go", "package yaml\n\ntype Node struct{}\n"},
		{"lib/st/a_gen.go", "//go:build ignore\n\npackage main\n"},
		{"lib/st/st.go", "package storage\n\ntype Store struct{}\n\nfunc New() Store { return Store{} }\n"},
		{"cmd/main.go", main},
	} {
		f, err := gosrc.New().Parse(s.path, []byte(s.src))
		if err != nil || f.HasError {
			t.Fatalf("parse %s: %v %v", s.path, err, f.ErrorSpots)
		}
		files = append(files, f)
	}
	ix := index(files, map[string]string{"go.mod": "module github.com/acme/app\n"})
	for _, r := range ix.ResolveRefs("cmd/main.go") {
		if !r.Found {
			t.Errorf("ref not found: %+v", r)
		}
		refs = append(refs, r.Call.Callee+" "+r.To)
	}
	for _, r := range ix.ResolveCalls("cmd/main.go") {
		if r.Found {
			calls = append(calls, r.Call.Callee+" "+r.To)
		}
	}
	return refs, calls
}

func TestGoRefsFollowTheRealPackageName(t *testing.T) {
	for _, c := range []struct {
		name, src   string
		refs, calls []string
	}{
		{"mention only", `package main

import "github.com/acme/app/lib/go-yaml"

var n yaml.Node
var d = yaml.Default
`, []string{"yaml lib/go-yaml/yaml.go"}, nil},
		{"called and mentioned", `package main

import "github.com/acme/app/lib/go-yaml"

func main() { var n yaml.Node = yaml.New(); _ = n }
`, nil, []string{"yaml.New lib/go-yaml/yaml.go"}},
		{"ordinary import and local variable", `package main

import "github.com/acme/app/lib/store"

type T struct{ Field int }

func main() { var s T; _ = s.Field; var x store.Store; _ = x }
`, []string{"store lib/store/store.go"}, nil},
		{"explicit alias", `package main

import y "github.com/acme/app/lib/go-yaml"

type T struct{ Field int }

func main() { var yaml T; _ = yaml.Field; var n y.Node; _ = n }
`, []string{"y lib/go-yaml/yaml.go"}, nil},
		{"alias beside the same package name", `package main

import (
	y "github.com/acme/app/other/go-yaml"
	"github.com/acme/app/lib/go-yaml"
)

var a y.Node
var b yaml.Node
`, []string{"y other/go-yaml/yaml.go", "yaml lib/go-yaml/yaml.go"}, nil},
		{"local variable named like the folder", `package main

import "github.com/acme/app/lib/st"

type T struct{ F int }

func (T) Run() {}

func main() { var st T; st.Run(); _ = st.F; var x storage.Store; _ = x }
`, []string{"storage lib/st/a_gen.go"}, nil},
		{"passed along without a call, package named unlike its folder", `package main

import "github.com/acme/app/lib/st"

func use(any) {}

func main() { use(storage.New) }
`, []string{"storage lib/st/a_gen.go"}, nil},
	} {
		refs, calls := goRefs(t, c.src)
		if !reflect.DeepEqual(refs, c.refs) || !reflect.DeepEqual(calls, c.calls) {
			t.Errorf("%s: refs %v calls %v, want %v %v", c.name, refs, calls, c.refs, c.calls)
		}
	}
}
