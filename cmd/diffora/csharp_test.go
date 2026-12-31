//go:build !notreesitter

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestScanTracesCSharpCalls(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write(t, dir, ".diffora/stations.yaml", `stations:
  - {id: app, name: App, files: ["app/**"]}
  - {id: lib, name: Library, files: ["lib/**"]}
  - {id: shared, name: Shared, files: ["shared/**"]}
edges: []
hide: [".diffora/**"]
`)
	write(t, dir, "lib/ZHelper.cs", `namespace Shop.Core {
		public class Helper {
			public static void Run() {}
			public void Instance() {}
			public Helper() {}
		}
	}`)
	// The namespace has more than one class, and its first file is NOT the
	// defining file of Helper.
	write(t, dir, "shared/AOther.cs", "namespace Shop.Core; public class Other {}")
	write(t, dir, "app/Program.cs", `using Shop.Core;
	using H = Shop.Core.Helper;
	using Core = Shop.Core;
	using static Shop.Core.Helper;
	namespace Shop.App;
	class Program {
		void Work() {
			Helper.Run();
			H.Run();
			Core.Helper.Run();
			Run();
			Shop.Core.Helper.Run();
			var h = new Helper();
			h.Instance();
		}
	}`)
	write(t, dir, "app/ProgramTests.cs", "using Shop.Core; class ProgramTests { void Test() { Helper.Run(); } }")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "C# fixture")
	var out, errw bytes.Buffer
	if code := run([]string{"scan", "-C", dir, "-sites", "20"}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	report := out.String()
	for _, want := range []string{"Read 4 source files", "app -> lib   6 uses", "Helper.Run  ->  lib/ZHelper.cs", "H.Run  ->  lib/ZHelper.cs", "Core.Helper.Run  ->  lib/ZHelper.cs", "Run  ->  lib/ZHelper.cs", "Shop.Core.Helper.Run  ->  lib/ZHelper.cs", "Helper  ->  lib/ZHelper.cs"} {
		if !strings.Contains(report, want) {
			t.Errorf("scan missing %q in:\n%s", want, report)
		}
	}
	for _, bad := range []string{"app -> shared", "ProgramTests.cs:", "h.Instance  ->", "grammar errors"} {
		if strings.Contains(report, bad) {
			t.Errorf("scan wrongly reports %q in:\n%s", bad, report)
		}
	}
}

// A supported direct C# call participates in the existing review gate even
// without a using statement. Unsupported namespace scopes must still ask for
// a person rather than treating an untraced file as safe.
func TestReviewCSharpStaticCallAndUnsupportedScope(t *testing.T) {
	const bill = "src/billing/Bill.cs"
	base := map[string]string{
		stationPath:              blocking,
		"src/payments/Charge.cs": "namespace Shop.Payments; public class Charge { public static void Run() {} }",
		"src/checkout/Buy.cs":    "namespace Shop.Checkout; public class Buy {}",
		bill:                     "namespace Shop.Billing; class Bill { void Work() {} }",
	}
	dir := reviewRepo(t, base)
	commit(t, dir, map[string]string{bill: "namespace Shop.Billing;\nclass Bill {\n void Work() { Shop.Payments.Charge.Run(); }\n}"})
	r, code := reviewPR(t, dir)
	if code != block || r.Outcome != "block" || len(r.Findings) != 1 || r.Findings[0].Station != "payments" || r.Findings[0].File != bill || r.Findings[0].Line != 3 {
		t.Fatalf("C# direct static call: exit %d %+v", code, r)
	}

	commit(t, dir, map[string]string{bill: "namespace Shop.Billing { class Bill { void Work() { Shop.Payments.Charge.Run(); } } }\nnamespace Other { class Extra {} }"})
	r, code = reviewPR(t, dir)
	if code != ask || r.Outcome != "ask" {
		t.Fatalf("unsupported C# namespace scopes should ask: exit %d %+v", code, r)
	}
}
