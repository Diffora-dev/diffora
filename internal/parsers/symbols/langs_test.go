package symbols

import (
	"path"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

func index(files []lang.File, extra map[string]string) *Index {
	all := []string{}
	for _, f := range files {
		all = append(all, f.Path)
	}
	for p := range extra {
		all = append(all, p)
	}
	ws := LoadWorkspace(all, func(p string) ([]byte, error) { return []byte(extra[p]), nil }, func(p string) bool { return true })
	ix := NewIndex(files, ws, func(p string) string {
		switch {
		case strings.HasPrefix(p, "web/") || strings.HasPrefix(p, "cmd/") || strings.HasPrefix(p, "client/"):
			return "caller"
		}
		return "lib"
	})
	ix.SetFiles(all)
	return ix
}

func landing(t *testing.T, ix *Index, file, callee string) Resolved {
	t.Helper()
	for _, r := range ix.ResolveCalls(file) {
		if r.Call.Callee == callee {
			return r
		}
	}
	t.Fatalf("no resolved call %q in %s; got %+v", callee, file, ix.ResolveCalls(file))
	return Resolved{}
}

func TestPythonImportsCallsAndReExports(t *testing.T) {
	files := []lang.File{
		{Path: "app/__init__.py",
			Imports: []lang.Import{{Module: ".core", Specs: []lang.Spec{{Imported: "run", Local: "run"}}}},
			Exports: []lang.Export{{Name: "run", Original: "run", Module: ".core"}}},
		{Path: "app/core.py", Defs: []lang.Def{{Name: "run", Kind: "function", StartLine: 1, EndLine: 5}, {Name: "Runner", Kind: "class", StartLine: 7, EndLine: 20}, {Name: "Runner.go", Kind: "method", StartLine: 8, EndLine: 12}}},
		{Path: "app/util/__init__.py"},
		{Path: "app/util/text.py", Defs: []lang.Def{{Name: "clean", Kind: "function", StartLine: 1, EndLine: 3}}},
		{Path: "web/main.py",
			Imports: []lang.Import{
				{Module: "app.core", Specs: []lang.Spec{{Imported: "*", Local: "app"}}},
				{Module: "app", Specs: []lang.Spec{{Imported: "run", Local: "run"}}},
				{Module: "app.util", Specs: []lang.Spec{{Imported: "text", Local: "text"}}},
				{Module: "app.core", Specs: []lang.Spec{{Imported: "Runner", Local: "Runner"}}},
				{Module: "requests", Specs: []lang.Spec{{Imported: "*", Local: "requests"}}},
			},
			Calls: []lang.Call{
				{Callee: "app.core.run", Name: "run", Root: "app", Line: 10, In: "main"},
				{Callee: "run", Name: "run", Root: "run", Line: 11, In: "main"},
				{Callee: "text.clean", Name: "clean", Root: "text", Line: 12, In: "main"},
				{Callee: "Runner.go", Name: "go", Root: "Runner", Line: 13, In: "main"},
				{Callee: "requests.get", Name: "get", Root: "requests", Line: 14, In: "main"},
			}},
	}
	ix := index(files, nil)
	cases := []struct{ callee, to, def string }{
		{"app.core.run", "app/core.py", "run"},      // `import app.core` then app.core.run(): the module path is skipped
		{"run", "app/core.py", "run"},               // re-exported by app/__init__.py
		{"text.clean", "app/util/text.py", "clean"}, // `from app.util import text`: text is a module
		{"Runner.go", "app/core.py", "Runner.go"},   // a call on an imported class lands on the method
	}
	for _, c := range cases {
		r := landing(t, ix, "web/main.py", c.callee)
		if !r.Found || r.To != c.to || r.Def.Name != c.def || r.Kind != Internal {
			t.Errorf("%s: got %+v, want %s %s", c.callee, r, c.to, c.def)
		}
	}
	if r := landing(t, ix, "web/main.py", "requests.get"); r.Kind != External || r.Found {
		t.Errorf("requests.get should be external, got %+v", r)
	}
}

func TestPythonRelativeImportsAndSourceRoots(t *testing.T) {
	files := []lang.File{
		{Path: "services/billing/billing/__init__.py"},
		{Path: "services/billing/billing/pay.py", Defs: []lang.Def{{Name: "charge", Kind: "function", StartLine: 1, EndLine: 4}}},
		{Path: "services/billing/billing/api/__init__.py"},
		{Path: "services/billing/billing/api/views.py",
			Imports: []lang.Import{{Module: "..pay", Specs: []lang.Spec{{Imported: "charge", Local: "charge"}}}},
			Calls:   []lang.Call{{Callee: "charge", Name: "charge", Root: "charge", Line: 5}}},
		{Path: "web/app.py",
			// The package lives in services/billing, so it is importable as billing.pay.
			Imports: []lang.Import{{Module: "billing.pay", Specs: []lang.Spec{{Imported: "charge", Local: "charge"}}}},
			Calls:   []lang.Call{{Callee: "charge", Name: "charge", Root: "charge", Line: 3}}},
	}
	ix := index(files, nil)
	if r := landing(t, ix, "services/billing/billing/api/views.py", "charge"); !r.Found || r.To != "services/billing/billing/pay.py" {
		t.Errorf("relative import: %+v", r)
	}
	if r := landing(t, ix, "web/app.py", "charge"); !r.Found || r.To != "services/billing/billing/pay.py" {
		t.Errorf("source root import: %+v", r)
	}
	if to, kind := ix.ResolveModule("web/app.py", "billing.nothere"); kind != Unresolved || to != "" {
		t.Errorf("a missing module inside a known package is unresolved, got %q %s", to, kind)
	}
	if _, kind := ix.ResolveModule("web/app.py", "os.path"); kind != External {
		t.Errorf("os.path should be external, got %s", kind)
	}
}

func TestJavaImportsStaticImportsAndSamePackage(t *testing.T) {
	files := []lang.File{
		{Path: "lib/src/main/java/com/foo/Util.java", Package: "com.foo",
			Defs: []lang.Def{{Name: "Util", Kind: "class", StartLine: 1, EndLine: 30}, {Name: "Util.helper", Kind: "method", StartLine: 3, EndLine: 5}, {Name: "Util.go", Kind: "method", StartLine: 7, EndLine: 9}}},
		{Path: "lib/src/main/java/com/foo/model/Item.java", Package: "com.foo.model",
			Defs: []lang.Def{{Name: "Item", Kind: "class", StartLine: 1, EndLine: 20}, {Name: "Item.make", Kind: "method", StartLine: 4, EndLine: 6}}},
		{Path: "client/src/main/java/com/foo/Main.java", Package: "com.foo",
			Imports: []lang.Import{
				{Module: "com.foo.model.Item", Specs: []lang.Spec{{Imported: "Item", Local: "Item"}}},
				{Module: "com.foo.Util", Specs: []lang.Spec{{Imported: "helper", Local: "helper"}}},
				{Module: "java.util.List", Specs: []lang.Spec{{Imported: "List", Local: "List"}}},
			},
			Calls: []lang.Call{
				{Callee: "Item.make", Name: "make", Root: "Item", Line: 10, In: "Main.run"},
				{Callee: "helper", Name: "helper", Root: "helper", Line: 11, In: "Main.run"},
				{Callee: "Util.go", Name: "go", Root: "Util", Line: 12, In: "Main.run"}, // same package: no import needed
				{Callee: "List.of", Name: "of", Root: "List", Line: 13, In: "Main.run"},
			}},
	}
	ix := index(files, nil)
	for _, c := range []struct{ callee, to, def string }{
		{"Item.make", "lib/src/main/java/com/foo/model/Item.java", "Item.make"},
		{"helper", "lib/src/main/java/com/foo/Util.java", "Util.helper"},
		{"Util.go", "lib/src/main/java/com/foo/Util.java", "Util.go"},
	} {
		r := landing(t, ix, "client/src/main/java/com/foo/Main.java", c.callee)
		if !r.Found || r.To != c.to || r.Def.Name != c.def {
			t.Errorf("%s: got %+v, want %s %s", c.callee, r, c.to, c.def)
		}
	}
	if r := landing(t, ix, "client/src/main/java/com/foo/Main.java", "List.of"); r.Kind != External {
		t.Errorf("java.util.List should be external, got %+v", r)
	}
	if _, kind := ix.ResolveModule("client/src/main/java/com/foo/Main.java", "com.foo.model.*"); kind != Internal {
		t.Errorf("a wildcard import of a known package is internal, got %s", kind)
	}
	if _, kind := ix.ResolveModule("client/src/main/java/com/foo/Main.java", "com.foo.Missing"); kind != Unresolved {
		t.Errorf("a missing class in a known package is unresolved, got %s", kind)
	}
}

func TestGoPackagesAreFolders(t *testing.T) {
	files := []lang.File{
		{Path: "pkg/util/a.go", Package: "util", Defs: []lang.Def{{Name: "Fmt", Kind: "function", StartLine: 3, EndLine: 5}}},
		{Path: "pkg/util/b.go", Package: "util", Defs: []lang.Def{{Name: "Helper", Kind: "function", StartLine: 3, EndLine: 5}}},
		{Path: "pkg/dirname/x.go", Package: "dirname", Defs: []lang.Def{{Name: "Do", Kind: "function", StartLine: 3, EndLine: 5}}},
		{Path: "pkg/util/a_test.go", Package: "util", Defs: []lang.Def{{Name: "TestX", Kind: "function", StartLine: 1, EndLine: 2}}},
		{Path: "cmd/app/main.go", Package: "main",
			Imports: []lang.Import{
				{Module: "github.com/acme/app/pkg/util", Specs: []lang.Spec{{Imported: "*", Local: "util"}}},
				{Module: "github.com/acme/app/pkg/dirname", Specs: []lang.Spec{{Imported: "*", Local: "dirname"}}},
				{Module: "fmt", Specs: []lang.Spec{{Imported: "*", Local: "fmt"}}},
			},
			Calls: []lang.Call{
				{Callee: "util.Helper", Name: "Helper", Root: "util", Line: 8, In: "main"},
				{Callee: "dirname.Do", Name: "Do", Root: "dirname", Line: 9, In: "main"},
				{Callee: "fmt.Println", Name: "Println", Root: "fmt", Line: 10, In: "main"},
			}},
	}
	ix := index(files, map[string]string{"go.mod": "module github.com/acme/app\n\ngo 1.22\n"})
	if r := landing(t, ix, "cmd/app/main.go", "util.Helper"); !r.Found || r.To != "pkg/util/b.go" || r.Def.Name != "Helper" {
		t.Errorf("a name defined in a sibling file of the package: %+v", r)
	}
	if r := landing(t, ix, "cmd/app/main.go", "dirname.Do"); !r.Found || r.To != "pkg/dirname/x.go" {
		t.Errorf("dirname.Do: %+v", r)
	}
	if r := landing(t, ix, "cmd/app/main.go", "fmt.Println"); r.Kind != External {
		t.Errorf("fmt is the standard library: %+v", r)
	}
	if _, kind := ix.ResolveModule("cmd/app/main.go", "github.com/acme/app/pkg/missing"); kind != Unresolved {
		t.Errorf("a missing package of this module is unresolved, got %s", kind)
	}
}

func TestGoPackageNameCanDifferFromTheFolder(t *testing.T) {
	files := []lang.File{
		{Path: "pkg/go-kit/kit.go", Package: "kit", Defs: []lang.Def{{Name: "New", Kind: "function", StartLine: 1, EndLine: 3}}},
		{Path: "cmd/main.go", Package: "main",
			Imports: []lang.Import{{Module: "github.com/acme/app/pkg/go-kit", Specs: []lang.Spec{{Imported: "*", Local: "go-kit"}}}},
			Calls:   []lang.Call{{Callee: "kit.New", Name: "New", Root: "kit", Line: 4}}},
	}
	ix := index(files, map[string]string{"go.mod": "module github.com/acme/app\n"})
	if r := landing(t, ix, "cmd/main.go", "kit.New"); !r.Found || r.To != "pkg/go-kit/kit.go" {
		t.Errorf("the package's own name is used when the folder name differs: %+v", r)
	}
}

func TestGoModuleLineMayEndInAComment(t *testing.T) {
	ix := index([]lang.File{{Path: "pkg/util/a.go", Package: "util"}, {Path: "cmd/main.go", Package: "main"}},
		map[string]string{"go.mod": "module github.com/acme/app // the app\n"})
	if to, kind := ix.ResolveModule("cmd/main.go", "github.com/acme/app/pkg/util"); kind != Internal || to != "pkg/util/a.go" {
		t.Errorf("an import of this repo: %s %s", kind, to)
	}
}

func TestCrossStationUsesAcrossLanguages(t *testing.T) {
	files := []lang.File{
		{Path: "lib/a/core.py", Defs: []lang.Def{{Name: "run", Kind: "function", StartLine: 1, EndLine: 4}}},
		{Path: "web/main.py", Imports: []lang.Import{{Module: "lib.a.core", Specs: []lang.Spec{{Imported: "run", Local: "run"}}}},
			Calls: []lang.Call{{Callee: "run", Name: "run", Root: "run", Line: 3, In: "main"}}},
	}
	ix := index(files, nil)
	uses := ix.CrossStation()
	if len(uses) != 1 || uses[0].From != "caller" || uses[0].To != "lib" || uses[0].Sites[0].Symbol != "run" {
		t.Fatalf("cross-station uses: %+v", uses)
	}
}

func TestIsTestAcrossLanguages(t *testing.T) {
	for p, want := range map[string]bool{
		"pkg/util/a_test.go": true, "pkg/util/a.go": false,
		"app/test_core.py": true, "app/core_test.py": true, "conftest.py": true, "app/core.py": false, "tests/helpers.py": true,
		"src/main/java/com/foo/FooTest.java": true, "src/main/java/com/foo/FooTests.java": true, "src/main/java/com/foo/FooIT.java": true,
		"src/test/java/com/foo/Helper.java": true, "src/main/java/com/foo/Foo.java": false, "src/main/java/com/foo/Item.java": false,
		"src/main/java/com/foo/TestClock.java": true, "src/main/java/com/foo/Testimonial.java": false, "src/main/java/com/foo/TestableClock.java": false,
	} {
		if got := IsTest(p); got != want {
			t.Errorf("IsTest(%q) = %v, want %v", p, got, want)
		}
	}
	_ = path.Base
}
