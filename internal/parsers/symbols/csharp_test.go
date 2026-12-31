package symbols

import (
	"slices"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

func TestCSharpNamespaceResolution(t *testing.T) {
	const p = "app/Program.cs"
	call := func(callee, name, root string) lang.Call {
		return lang.Call{Callee: callee, Name: name, Root: root}
	}
	ix := NewIndex([]lang.File{
		{Path: p, Package: "Shop.App", Imports: []lang.Import{
			{Module: "Shop.Core"},
			{Module: "Shop.Core.Helper", Alias: true, Specs: []lang.Spec{{Imported: "*", Local: "H"}}},
			{Module: "Shop.Core", Alias: true, Specs: []lang.Spec{{Imported: "*", Local: "C"}}},
			{Module: "Shop.Core.Helper", Specs: []lang.Spec{{Imported: "*"}}},
			{Module: "First"}, {Module: "Second"},
		}, Calls: []lang.Call{
			call("Helper.Run", "Run", "Helper"),
			call("H.Run", "Run", "H"),
			call("C.Helper.Run", "Run", "C"),
			call("Run", "Run", "Run"),
			call("Shop.Core.Helper.Run", "Run", "Shop"),
			call("Sibling.Go", "Go", "Sibling"),
			{Callee: "H", Name: "H", Root: "H", Constructor: true},
			call("Helper.Instance", "Instance", "Helper"), // nonstatic method
			call("Dup.Run", "Run", "Dup"),                 // two imported namespaces
			call("First.Repeated.Run", "Run", "First"),    // two assemblies
			call("obj.Run", "Run", "obj"),                 // type inference is out of scope
		}},
		{Path: "shared/A.cs", Package: "Shop.Core", Defs: []lang.Def{{Name: "Other", Kind: "class"}}},
		{Path: "lib/Z.cs", Package: "Shop.Core", Defs: []lang.Def{
			{Name: "Helper", Kind: "class", StartLine: 1, EndLine: 10},
			{Name: "Helper.Run", Kind: "method", Static: true, StartLine: 3, EndLine: 3},
			{Name: "Helper.Instance", Kind: "method", StartLine: 5, EndLine: 5},
		}},
		{Path: "app/Sibling.cs", Package: "Shop.App", Defs: []lang.Def{{Name: "Sibling", Kind: "class"}, {Name: "Sibling.Go", Kind: "method", Static: true}}},
		{Path: "first/Dup.cs", Package: "First", Defs: []lang.Def{{Name: "Dup", Kind: "class"}, {Name: "Dup.Run", Kind: "method", Static: true}}},
		{Path: "second/Dup.cs", Package: "Second", Defs: []lang.Def{{Name: "Dup", Kind: "class"}, {Name: "Dup.Run", Kind: "method", Static: true}}},
		{Path: "first/Generic.cs", Package: "First", Defs: []lang.Def{{Name: "Generic", Kind: "class"}, {Name: "Generic", Kind: "class"}, {Name: "Generic.Run", Kind: "method", Static: true}}},
		{Path: "first/A.cs", Package: "First", Defs: []lang.Def{{Name: "Repeated", Kind: "class"}, {Name: "Repeated.Run", Kind: "method", Static: true}}},
		{Path: "first/B.cs", Package: "First", Defs: []lang.Def{{Name: "Repeated", Kind: "class"}, {Name: "Repeated.Run", Kind: "method", Static: true}}},
	}, Workspace{}, nil)

	if got := ix.Targets(p, lang.Import{Module: "Shop.Core"}); !slices.Equal(got, []string{"lib/Z.cs", "shared/A.cs"}) {
		t.Errorf("namespace files %q", got)
	}
	for _, tc := range []struct {
		spec string
		file string
		kind Kind
	}{
		{"Shop.Core.Helper", "lib/Z.cs", Internal},
		{"Shop.Core", "lib/Z.cs", Internal},
		{"Shop.Core.Missing", "", Unresolved},
		{"First.Repeated", "", Unresolved},
		{"First.Generic", "", Unresolved},
		{"System.Text", "", External},
	} {
		if f, k := ix.ResolveModule(p, tc.spec); f != tc.file || k != tc.kind {
			t.Errorf("resolve %s = %q,%s want %q,%s", tc.spec, f, k, tc.file, tc.kind)
		}
	}
	got := ix.ResolveCalls(p)
	var names []string
	for _, r := range got {
		names = append(names, r.Call.Callee+" -> "+r.To+" ("+r.Symbol+")")
		if r.Symbol == "Helper.Run" && r.Def.StartLine != 3 {
			t.Errorf("call should reach actual static method, got %+v", r.Def)
		}
	}
	want := []string{
		"Helper.Run -> lib/Z.cs (Helper.Run)",
		"H.Run -> lib/Z.cs (Helper.Run)",
		"C.Helper.Run -> lib/Z.cs (Helper.Run)",
		"Run -> lib/Z.cs (Helper.Run)",
		"Shop.Core.Helper.Run -> lib/Z.cs (Helper.Run)",
		"Sibling.Go -> app/Sibling.cs (Sibling.Go)",
		"H -> lib/Z.cs (Helper)",
	}
	if !slices.Equal(names, want) {
		t.Fatalf("calls:\n%q\nwant:\n%q", names, want)
	}
}

func TestCSharpImportsExcludeChildNamespaces(t *testing.T) {
	const from = "app/Program.cs"
	ix := NewIndex([]lang.File{
		{Path: from, Imports: []lang.Import{{Module: "Shop"}, {Module: "Shop.Core"}}},
		{Path: "lib/Order.cs", Package: "Shop.Core", Defs: []lang.Def{{Name: "Order", Kind: "class"}}},
		{Path: "child/Receipt.cs", Package: "Shop.Core.Child", Defs: []lang.Def{{Name: "Receipt", Kind: "class"}}},
	}, Workspace{}, dirOf)

	uses := ix.CrossImports()
	if len(uses) != 1 || uses[0].From != "app" || uses[0].To != "lib" {
		t.Errorf("cross-station imports = %+v, want only app -> lib", uses)
	} else if sites := uses[0].Sites; len(sites) != 1 || sites[0].Callee != "Shop.Core" {
		t.Errorf("import sites = %+v, want only Shop.Core", sites)
	}
	if file, kind := ix.ResolveModule(from, "Shop"); file != "" || kind != Unresolved {
		t.Errorf("parent namespace without a declaring file = %q, %s; want unresolved", file, kind)
	}
	if got := ix.Targets(from, lang.Import{Module: "Shop.Core.Child"}); !slices.Equal(got, []string{"child/Receipt.cs"}) {
		t.Errorf("explicit child namespace targets = %v, want child/Receipt.cs", got)
	}
}

func TestCSharpTestFiles(t *testing.T) {
	for _, tc := range []struct {
		p    string
		want bool
	}{
		{"src/OrderTests.cs", true},
		{"src/Order.Tests/Fixture.cs", true},
		{"src/Orders.cs", false},
		{"src/TestsLibrary.cs", false},
		{"src/Order.Tests/Fixture.java", false},
	} {
		if got := IsTest(tc.p); got != tc.want {
			t.Errorf("IsTest(%q)=%v, want %v", tc.p, got, tc.want)
		}
	}
}
