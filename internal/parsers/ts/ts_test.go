//go:build !notreesitter

package ts_test

import (
	"reflect"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/parsers/ts"
)

func parse(t *testing.T, path, src string) lang.File {
	t.Helper()
	f, err := ts.New().Parse(path, []byte(src))
	if err != nil || f.HasError {
		t.Fatalf("%v %v", err, f.ErrorSpots)
	}
	return f
}

func modules(f lang.File) []string {
	var out []string
	for _, im := range f.Imports {
		out = append(out, im.Module)
	}
	return out
}

func TestImportRequire(t *testing.T) {
	a := parse(t, "a.ts", "import x = require('./y')\nx.run()\n")
	want := []lang.Import{{Module: "./y", Specs: []lang.Spec{{Imported: "*", Local: "x"}}, Line: 1, EndLine: 1}}
	if !reflect.DeepEqual(a.Imports, want) {
		t.Fatalf("%+v", a.Imports)
	}
	y := parse(t, "y.ts", "export function run() {}\n")
	ix := symbols.NewIndex([]lang.File{a, y}, symbols.Workspace{}, nil)
	got := ix.ResolveCalls("a.ts")
	if len(got) != 1 || !got[0].Found || got[0].To != "y.ts" || got[0].Def.Name != "run" {
		t.Errorf("%+v", got)
	}
}

func TestDynamicImport(t *testing.T) {
	f := parse(t, "a.ts", "async function f(name: string) {\n  await import('./lazy')\n  import(/* webpackChunkName: \"t\" */ `./tpl`).then(g)\n  import(name)\n  import(`./${name}`)\n  import('./d/' + name)\n}\n")
	if got, want := modules(f), []string{"./lazy", "./tpl"}; !reflect.DeepEqual(got, want) {
		t.Errorf("modules = %q, want %q", got, want)
	}
	for _, c := range f.Calls {
		if c.Callee == "import" && (c.Line == 2 || c.Line == 3) {
			t.Errorf("literal import() also recorded as a call: %+v", c)
		}
	}
}

func TestDefaultExportNames(t *testing.T) {
	for src, want := range map[string][]string{
		"export default function Foo() {}\n":  {"default"},
		"export default class Foo {}\n":       {"default"},
		"export default function* Foo() {}\n": {"default"},
		"export default interface Foo {}\n":   {"default"},
		"export function Bar() {}\n":          {"Bar"},
	} {
		var got []string
		for _, e := range parse(t, "a.ts", src).Exports {
			got = append(got, e.Name)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: exports = %q, want %q", src, got, want)
		}
	}
}

const refsSample = `import { Store, type Opts } from "./store";
import * as util from "./util";
export { Store } from "./store";
export * from "./util";

export const store: Store = new Store();

export function make(o: Opts) {
  return { util, value: util.fmt(o) };
}

export { make as build };
`

func TestRefsSkipImportsAndReExports(t *testing.T) {
	f := parse(t, "src/app.ts", refsSample)
	want := []lang.Ref{
		{Name: "Store", Line: 6}, {Name: "Store", Line: 6},
		{Name: "Opts", Line: 8, In: "make"},
		{Name: "util", Line: 9, In: "make"}, {Name: "util", Line: 9, In: "make"},
	}
	if !reflect.DeepEqual(f.Refs, want) {
		t.Fatalf("refs:\n got %+v\nwant %+v", f.Refs, want)
	}
}

func TestCalls(t *testing.T) {
	src := `import { api } from "./api"
import Store from "./store"
export async function load(id: string) {
  const s = new Store(id)
  api.get(id).then(r => r)
  api.get(id).a.then()
  ;(await api.fetch(id)).json()
  s!.save()
  ;(s as any).drop()
  ;(api.get(id))()
  await import("./lazy")
  helper()
}
const helper = () => Store.create().x.y()
class K { m() { this.n() } n() {} }
`
	type c struct{ Callee, Name, Root, In string }
	var got []c
	for _, x := range parse(t, "a.ts", src).Calls {
		got = append(got, c{x.Callee, x.Name, x.Root, x.In})
	}
	want := []c{
		{"Store", "Store", "Store", "load"},
		{"api.get", "get", "api", "load"},
		{"api.get", "get", "api", "load"},
		{"api.fetch", "fetch", "api", "load"},
		{"s!.save", "save", "s", "load"},
		{"(s as any).drop", "drop", "", "load"},
		{"(api.get(id))", "", "api", "load"},
		{"api.get", "get", "api", "load"},
		{"helper", "helper", "helper", "load"},
		{"Store.create", "create", "Store", "helper"},
		{"this.n", "n", "", "K.m"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("calls:\n got %+v\nwant %+v", got, want)
	}
}

func TestSyntaxErrorsAreReported(t *testing.T) {
	f, err := ts.New().Parse("bad.ts", []byte("const a = 1\nfunction broken( {\n  return 2\n}\n"))
	if err != nil || !f.HasError {
		t.Fatalf("expected the syntax error to be flagged, got %+v %v", f, err)
	}
	if want := []string{"2:1  function broken( { return 2 }"}; !reflect.DeepEqual(f.ErrorSpots, want) {
		t.Fatalf("error spots: got %q want %q", f.ErrorSpots, want)
	}
}
