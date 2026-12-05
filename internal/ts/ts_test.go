//go:build !notreesitter

package ts

import (
	"reflect"
	"sort"
	"testing"

	"github.com/Diffora-dev/diffora/internal/lang"
)

const jsSample = `import { send } from "./mail.js";
import helper from "./helper.js";
import * as fmt from "./fmt.mjs";

export function order(id) {
  return send(id);
}

export const other = () => helper(id);

class Queue {
  run(job) {
    return fmt.format(job);
  }
}
`

const jsxSample = `import { Card } from "./card.jsx";

export function App() {
  return <Card title="x" />;
}
`

func parseFile(t *testing.T, path, src string) lang.File {
	t.Helper()
	f, err := New().Parse(path, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if f.HasError {
		t.Fatalf("%s: syntax errors: %v", path, f.ErrorSpots)
	}
	return f
}

func TestHandles(t *testing.T) {
	for _, p := range []string{"a/b.js", "a/b.jsx", "a/b.mjs", "a/b.cjs", "a/b.ts", "a/b.tsx"} {
		if !New().Handles(p) {
			t.Fatalf("%s should be handled", p)
		}
	}
	// Declaration files carry no calls, minified files are noise.
	for _, p := range []string{"a/b.d.ts", "a/b.min.js", "a/b.py", "a/b.json"} {
		if New().Handles(p) {
			t.Fatalf("%s should not be handled", p)
		}
	}
}

func TestJavaScriptImports(t *testing.T) {
	f := parseFile(t, "src/app.js", jsSample)
	var got []string
	for _, i := range f.Imports {
		got = append(got, i.Module)
	}
	want := []string{"./mail.js", "./helper.js", "./fmt.mjs"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("imports: got %v want %v", got, want)
	}
	first := f.Imports[0].Specs
	if len(first) != 1 || first[0].Imported != "send" || first[0].Local != "send" {
		t.Fatalf("first import specs: %+v", first)
	}
}

func TestJavaScriptDefsAndCalls(t *testing.T) {
	f := parseFile(t, "src/app.js", jsSample)
	var defs []string
	for _, d := range f.Defs {
		defs = append(defs, d.Kind+":"+d.Name)
	}
	sort.Strings(defs)
	wantDefs := []string{
		"class:Queue",
		"const-function:other",
		"function:order",
		"method:Queue.run",
	}
	if !reflect.DeepEqual(defs, wantDefs) {
		t.Fatalf("defs: got %v want %v", defs, wantDefs)
	}

	type call struct{ Callee, In string }
	var calls []call
	for _, c := range f.Calls {
		calls = append(calls, call{c.Callee, c.In})
	}
	wantCalls := []call{
		{"send", "order"},
		{"helper", "other"},
		{"fmt.format", "Queue.run"},
	}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Fatalf("calls: got %v want %v", calls, wantCalls)
	}
}

func TestJSXIsParsed(t *testing.T) {
	f := parseFile(t, "src/App.jsx", jsxSample)
	if len(f.Imports) != 1 || f.Imports[0].Module != "./card.jsx" {
		t.Fatalf("imports: %+v", f.Imports)
	}
	var names []string
	for _, d := range f.Defs {
		names = append(names, d.Name)
	}
	if !reflect.DeepEqual(names, []string{"App"}) {
		t.Fatalf("defs: %v", names)
	}
}

func TestTypeScriptStillParses(t *testing.T) {
	f := parseFile(t, "src/app.ts", `import { send } from "./mail";
export function order(id: string) { return send(id); }
`)
	if len(f.Imports) != 1 || len(f.Calls) != 1 || f.Calls[0].Callee != "send" {
		t.Fatalf("imports %+v calls %+v", f.Imports, f.Calls)
	}
}
