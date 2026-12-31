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

func TestHandles(t *testing.T) {
	p := ts.New()
	for path, want := range map[string]bool{
		"a.ts": true, "src/b.tsx": true, "a.d.ts": false, "a.js": true, "a.jsx": true, "a.mjs": true, "a.cjs": false, "ts": false,
	} {
		if got := p.Handles(path); got != want {
			t.Errorf("Handles(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestImports(t *testing.T) {
	src := `import React from "react"
import { useState } from "react"
import { a as b, c } from "./m"
import * as ns from "./ns"
import Def, { x } from "./both"
import "./side"
import type { T } from "./types"
`
	want := []lang.Import{
		{Module: "react", Specs: []lang.Spec{{Imported: "default", Local: "React"}}, Line: 1, EndLine: 1},
		{Module: "react", Specs: []lang.Spec{{Imported: "useState", Local: "useState"}}, Line: 2, EndLine: 2},
		{Module: "./m", Specs: []lang.Spec{{Imported: "a", Local: "b"}, {Imported: "c", Local: "c"}}, Line: 3, EndLine: 3},
		{Module: "./ns", Specs: []lang.Spec{{Imported: "*", Local: "ns"}}, Line: 4, EndLine: 4},
		{Module: "./both", Specs: []lang.Spec{{Imported: "default", Local: "Def"}, {Imported: "x", Local: "x"}}, Line: 5, EndLine: 5},
		{Module: "./side", Line: 6, EndLine: 6},
		{Module: "./types", Specs: []lang.Spec{{Imported: "T", Local: "T"}}, Line: 7, EndLine: 7, Types: []string{"T"}, TypeOnly: true},
	}
	if got := parse(t, "a.ts", src).Imports; !reflect.DeepEqual(got, want) {
		t.Fatalf("imports:\n got %+v\nwant %+v", got, want)
	}
}

func TestExports(t *testing.T) {
	src := `const a = 1, b = 2
export { a, b as c }
export { x as y } from "./m"
export * from "./all"
export * as ns from "./ns"
export const k = 1, j = 2
export function f() {}
export class C {}
export type T = string
export default a
`
	want := []lang.Export{
		{Name: "a", Original: "a", Line: 2, EndLine: 2},
		{Name: "c", Original: "b", Line: 2, EndLine: 2},
		{Name: "y", Original: "x", Module: "./m", Line: 3, EndLine: 3},
		{Name: "*", Original: "*", Module: "./all", Line: 4, EndLine: 4},
		{Name: "*", Original: "*", Module: "./ns", Line: 5, EndLine: 5},
		{Name: "k", Original: "k", Line: 6},
		{Name: "j", Original: "j", Line: 6},
		{Name: "f", Original: "f", Line: 7},
		{Name: "C", Original: "C", Line: 8},
		{Name: "T", Original: "T", Line: 9},
		{Name: "default", Original: "a", Line: 10},
	}
	if got := parse(t, "a.ts", src).Exports; !reflect.DeepEqual(got, want) {
		t.Fatalf("exports:\n got %+v\nwant %+v", got, want)
	}
}

func TestDefs(t *testing.T) {
	src := `function f() {
  const inner = 1
}
function* gen() {}
class K {
  m() {}
}
const arrow = () => 1
const fn = function () {}
export const table = { a: 1 }
interface I {}
type T = string
enum E { A }
export default () => 2
`
	want := []lang.Def{
		{Name: "f", Kind: "function", StartLine: 1, EndLine: 3},
		{Name: "gen", Kind: "function", StartLine: 4, EndLine: 4},
		{Name: "K", Kind: "class", StartLine: 5, EndLine: 7},
		{Name: "K.m", Kind: "method", StartLine: 6, EndLine: 6},
		{Name: "arrow", Kind: "const-function", StartLine: 8, EndLine: 8},
		{Name: "fn", Kind: "const-function", StartLine: 9, EndLine: 9},
		{Name: "table", Kind: "const", StartLine: 10, EndLine: 10},
		{Name: "I", Kind: "type", StartLine: 11, EndLine: 11, Erased: true},
		{Name: "T", Kind: "type", StartLine: 12, EndLine: 12, Erased: true},
		{Name: "E", Kind: "type", StartLine: 13, EndLine: 13},
		{Name: "default", Kind: "function", StartLine: 14, EndLine: 14},
	}
	if got := parse(t, "a.ts", src).Defs; !reflect.DeepEqual(got, want) {
		t.Fatalf("defs:\n got %+v\nwant %+v", got, want)
	}
}

func TestTSX(t *testing.T) {
	src := `import { Button } from "./button"
export function App() {
  return <Button onClick={() => go()} />
}
`
	f := parse(t, "a.tsx", src)
	if want := []lang.Def{{Name: "App", Kind: "function", StartLine: 2, EndLine: 4}}; !reflect.DeepEqual(f.Defs, want) {
		t.Errorf("defs = %+v", f.Defs)
	}
	if want := []lang.Ref{{Name: "Button", Line: 3, In: "App"}}; !reflect.DeepEqual(f.Refs, want) {
		t.Errorf("refs = %+v", f.Refs)
	}
	if len(f.Calls) != 1 || f.Calls[0].Name != "go" || f.Calls[0].Line != 3 {
		t.Errorf("calls = %+v", f.Calls)
	}
	if g, _ := ts.New().Parse("a.ts", []byte(src)); !g.HasError {
		t.Error("JSX in a .ts file should be a syntax error")
	}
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

func TestRefs(t *testing.T) {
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

func TestJavaScriptModules(t *testing.T) {
	for _, name := range []string{"app.js", "app.jsx", "app.mjs"} {
		f := parse(t, name, `import { helper as run } from "./dep.mjs"
export var counter = 0
export function App() { return <span>{run(counter)}</span> }
`)
		if len(f.Exports) != 2 || f.Exports[0].Name != "counter" || f.Exports[1].Name != "App" {
			t.Errorf("%s exports: %+v", name, f.Exports)
		}
		if len(f.Calls) != 1 || f.Calls[0].Callee != "run" || f.Calls[0].Line != 3 {
			t.Errorf("%s calls: %+v", name, f.Calls)
		}
		if typed, _ := ts.New().Parse(name, []byte("const x: number = 1")); !typed.HasError {
			t.Errorf("%s accepted a TypeScript annotation", name)
		}
	}
}
