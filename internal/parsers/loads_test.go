//go:build !notreesitter

package parsers_test

import (
	"slices"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers"
)

// Code a file reaches without an import statement is listed: by its module, or
// with none when the name is worked out at run time.
func TestLoads(t *testing.T) {
	for _, c := range []struct {
		file, src string
		want      []string
	}{
		{"a.ts", `require("./b"); require(name); import(name); eval("1"); require.main;`, []string{"./b", "", "", ""}},
		{"a.ts", `import { b } from "./b"; import("./c"); b();`, nil},
		{"a.py", "import importlib\nimportlib.import_module(name)\nimport os\n", []string{"", ""}},
		{"A.java", `class A { void f() { Class.forName(n); Charset.forName("UTF-8"); com.foo.Bar.go(); } }`, []string{"", "com.foo.Bar"}},
		{"a.go", "package a\n\nimport \"plugin\"\n\n//go:linkname x y\n", []string{"", ""}},
	} {
		f, err := parsers.New().Parse(c.file, []byte(c.src))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range f.Loads {
			got = append(got, l.Module)
		}
		slices.Sort(got)
		slices.Sort(c.want)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %s: got %q, want %q", c.file, c.src, got, c.want)
		}
	}
}

func TestTypeOnlyImports(t *testing.T) {
	for _, c := range []struct {
		file, src string
		want      bool
	}{
		{"a.ts", `import type { T } from "./b"`, true},
		{"a.ts", `import { type T } from "./b"`, true},
		{"a.ts", `import { type T, f } from "./b"`, false},
		{"a.py", "if TYPE_CHECKING:\n    from b import T\n", true},
		{"a.py", "if TYPE_CHECKING:\n    pass\nelse:\n    from b import T\n", false},
	} {
		f, err := parsers.New().Parse(c.file, []byte(c.src))
		if err != nil || len(f.Imports) != 1 {
			t.Fatalf("%s: %v %+v", c.src, err, f.Imports)
		}
		if f.Imports[0].TypeOnly != c.want {
			t.Errorf("%s: TypeOnly %v", c.src, !c.want)
		}
	}
}
