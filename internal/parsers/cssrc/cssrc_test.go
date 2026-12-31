//go:build !notreesitter

package cssrc

import (
	"slices"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

func TestCSharpDeclarationsAndCalls(t *testing.T) {
	src := []byte(`global using Global = Shop.Core.Helper;
using Shop.Core /* comment */;
using static Shop.Core.Helper;
namespace Shop.App {
	using Alias = Shop.Core;
	public class Program {
		public static int Count() { return 1; }
		void Work(object Hidden) {
			// ordinary comment
			Helper.Run();
			Alias.Helper.Run<int>();
			Global.Run();
			Run();
			var value = new Helper<int>();
			value.Instance();
			Hidden.Run();
		}
		void Shadow() {
			var Helper = new Global();
			Helper.Instance();
		}
	}
}
`)
	f, err := New().Parse("Program.cs", src)
	if err != nil || f.HasError {
		t.Fatalf("parse: %v, errors: %v", err, f.ErrorSpots)
	}
	if f.Package != "Shop.App" {
		t.Fatalf("namespace %q", f.Package)
	}
	if len(f.Imports) != 4 {
		t.Fatalf("imports %+v", f.Imports)
	}
	for i, want := range []lang.Import{
		{Module: "Shop.Core.Helper", Alias: true, Specs: []lang.Spec{{Imported: "*", Local: "Global"}}},
		{Module: "Shop.Core"},
		{Module: "Shop.Core.Helper", Specs: []lang.Spec{{Imported: "*"}}},
		{Module: "Shop.Core", Alias: true, Specs: []lang.Spec{{Imported: "*", Local: "Alias"}}},
	} {
		got := f.Imports[i]
		if got.Module != want.Module || got.Alias != want.Alias || !slices.Equal(got.Specs, want.Specs) {
			t.Errorf("using %d: %+v want %+v", i, got, want)
		}
	}
	if len(f.Defs) != 4 || f.Defs[0].Name != "Program" || f.Defs[1].Name != "Program.Count" || !f.Defs[1].Static || f.Defs[2].Name != "Program.Work" || f.Defs[2].Static {
		t.Fatalf("definitions %+v", f.Defs)
	}
	// A local Helper declaration in Shadow hides the type there, not in Work.
	// Parameters and local variable receivers are never treated as types.
	var got []string
	for _, c := range f.Calls {
		got = append(got, c.Callee)
		if c.Callee == "Global" {
			if c.In != "Program.Shadow" {
				t.Errorf("%s enclosing method %q", c.Callee, c.In)
			}
		} else if c.In != "Program.Work" {
			t.Errorf("%s enclosing method %q", c.Callee, c.In)
		}
	}
	if want := []string{"Helper.Run", "Alias.Helper.Run", "Global.Run", "Run", "Helper", "Global"}; !slices.Equal(got, want) {
		t.Fatalf("calls %q want %q", got, want)
	}
	if !f.Calls[4].Constructor || f.Calls[4].Name != "Helper" || f.Calls[4].Root != "Helper" {
		t.Fatalf("constructor %+v", f.Calls[4])
	}
	if !f.Trivial[9] || f.Trivial[10] {
		t.Errorf("comment and code line detection failed: %+v", f.Trivial)
	}
}

func TestCSharpFileScopedAndNestedTypes(t *testing.T) {
	f, err := New().Parse("Core.cs", []byte(`namespace Shop.Core;
public class Outer {
	public class Inner {
		public static void Go() {}
	}
}
`))
	if err != nil || f.HasError || f.Package != "Shop.Core" {
		t.Fatalf("parse: %+v %v", f, err)
	}
	var names []string
	for _, d := range f.Defs {
		names = append(names, d.Name)
	}
	if !slices.Equal(names, []string{"Outer", "Outer.Inner", "Outer.Inner.Go"}) {
		t.Fatalf("definitions %q", names)
	}
}

func TestCSharpMultipleNamespaceScopesAreNotGuessed(t *testing.T) {
	f, err := New().Parse("Two.cs", []byte(`namespace A { class X { void F() { H.Go(); } } }
namespace B { class Y { void G() { H.Go(); } } }`))
	if err == nil || f.HasError || len(f.Calls) != 0 || len(f.Defs) != 0 {
		t.Fatalf("multi-namespace file should be reported as unsupported: %+v %v", f, err)
	}
}
