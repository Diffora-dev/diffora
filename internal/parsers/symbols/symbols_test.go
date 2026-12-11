package symbols

import (
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

// A small repo shaped like a monorepo: the storefront and landing apps
// call different functions of the notifications package, which re-exports them
// from separate files.
func fixture() (*Index, []string) {
	files := []lang.File{
		{Path: "apps/storefront/app/api/verify/route.ts",
			Imports: []lang.Import{{Module: "@acme/notifications", Specs: []lang.Spec{{Imported: "sendOrderReceiptEmail", Local: "sendOrderReceiptEmail"}}, Line: 1}},
			Calls:   []lang.Call{{Callee: "sendOrderReceiptEmail", Name: "sendOrderReceiptEmail", Root: "sendOrderReceiptEmail", Line: 211, In: "POST"}}},
		{Path: "apps/storefront/app/api/verify/route.test.ts",
			Imports: []lang.Import{{Module: "@acme/notifications", Specs: []lang.Spec{{Imported: "sendOrderReceiptEmail", Local: "send"}}}},
			Calls:   []lang.Call{{Callee: "send", Name: "send", Root: "send", Line: 5}}},
		{Path: "apps/landing/app/api/demo/route.ts",
			Imports: []lang.Import{{Module: "@acme/notifications", Specs: []lang.Spec{{Imported: "sendDemoRequestEmail", Local: "sendDemoRequestEmail"}}}},
			Calls:   []lang.Call{{Callee: "sendDemoRequestEmail", Name: "sendDemoRequestEmail", Root: "sendDemoRequestEmail", Line: 40, In: "POST"}}},
		{Path: "packages/notifications/src/index.ts",
			Exports: []lang.Export{
				{Name: "sendOrderReceiptEmail", Original: "sendOrderReceiptEmail", Module: "./order-receipt.js"},
				{Name: "*", Original: "*", Module: "./demo-request"},
			}},
		{Path: "packages/notifications/src/order-receipt.ts",
			Imports: []lang.Import{{Module: "./resend-client.js", Specs: []lang.Spec{{Imported: "getMailClient", Local: "getMailClient"}}}},
			Defs:    []lang.Def{{Name: "sendOrderReceiptEmail", Kind: "function", StartLine: 6, EndLine: 30}},
			Calls:   []lang.Call{{Callee: "getMailClient().emails.send", Name: "send", Root: "getMailClient", Line: 12, In: "sendOrderReceiptEmail"}}},
		{Path: "packages/notifications/src/demo-request.ts",
			Defs: []lang.Def{{Name: "sendDemoRequestEmail", Kind: "function", StartLine: 33, EndLine: 60}}},
		{Path: "packages/notifications/src/resend-client.ts",
			Defs: []lang.Def{{Name: "getMailClient", Kind: "function", StartLine: 1, EndLine: 9}}},
	}
	all := []string{}
	for _, f := range files {
		all = append(all, f.Path)
	}
	all = append(all, "packages/notifications/package.json", "apps/storefront/package.json")
	exists := func(p string) bool {
		for _, f := range files {
			if f.Path == p {
				return true
			}
		}
		return false
	}
	read := func(p string) ([]byte, error) {
		if p == "packages/notifications/package.json" {
			return []byte(`{"name":"@acme/notifications","main":"./src/index.ts","exports":{".":"./src/index.ts"}}`), nil
		}
		return []byte(`{"name":"@acme/storefront-app"}`), nil
	}
	ws := LoadWorkspace(all, read, exists)
	owner := func(p string) string {
		switch {
		case strings.HasPrefix(p, "apps/storefront/"):
			return "storefront"
		case strings.HasPrefix(p, "apps/landing/"):
			return "landing"
		case strings.HasPrefix(p, "packages/notifications/"):
			return "notifications"
		}
		return ""
	}
	return NewIndex(files, ws, owner), all
}

func TestWorkspaceEntry(t *testing.T) {
	ix, _ := fixture()
	pkg, sub, ok := ix.ws.Lookup("@acme/notifications")
	if !ok || sub != "" || pkg.Entry != "packages/notifications/src/index.ts" {
		t.Errorf("%+v %q %v", pkg, sub, ok)
	}
}

func TestResolveThroughReexport(t *testing.T) {
	ix, _ := fixture()
	got := ix.ResolveCalls("apps/storefront/app/api/verify/route.ts")
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	r := got[0]
	if !r.Found || r.To != "packages/notifications/src/order-receipt.ts" || r.Def.StartLine != 6 || r.Kind != Internal {
		t.Errorf("%+v", r)
	}
}

func TestResolveThroughExportStar(t *testing.T) {
	ix, _ := fixture()
	r := ix.ResolveCalls("apps/landing/app/api/demo/route.ts")
	if len(r) != 1 || !r[0].Found || r[0].To != "packages/notifications/src/demo-request.ts" {
		t.Errorf("%+v", r)
	}
}

func TestRenamedImportStillResolves(t *testing.T) {
	ix, _ := fixture()
	r := ix.ResolveCalls("apps/storefront/app/api/verify/route.test.ts")
	if len(r) != 1 || r[0].Symbol != "sendOrderReceiptEmail" || !r[0].Found {
		t.Errorf("%+v", r)
	}
}

func TestRelativeImportWithJsExtension(t *testing.T) {
	ix, _ := fixture()
	r := ix.ResolveCalls("packages/notifications/src/order-receipt.ts")
	if len(r) != 1 || !r[0].Found || r[0].To != "packages/notifications/src/resend-client.ts" {
		t.Errorf("%+v", r)
	}
}

func TestCrossStationSkipsTestsAndSameStation(t *testing.T) {
	ix, _ := fixture()
	uses := ix.CrossStation()
	pairs := map[string]int{}
	for _, u := range uses {
		pairs[u.From+">"+u.To] = len(u.Sites)
	}
	// storefront calls one function and landing calls another; the test file is ignored;
	// notifications calling its own resend-client is inside one station.
	if len(pairs) != 2 || pairs["storefront>notifications"] != 1 || pairs["landing>notifications"] != 1 {
		t.Errorf("%v", pairs)
	}
}

func TestExternalAndUnresolved(t *testing.T) {
	files := []lang.File{{Path: "a/x.ts",
		Imports: []lang.Import{
			{Module: "react", Specs: []lang.Spec{{Imported: "useState", Local: "useState"}}},
			{Module: "./missing", Specs: []lang.Spec{{Imported: "f", Local: "f"}}},
			{Module: "lodash", Specs: []lang.Spec{{Imported: "*", Local: "_"}}},
		},
		Calls: []lang.Call{
			{Callee: "useState", Name: "useState", Root: "useState", Line: 1},
			{Callee: "f", Name: "f", Root: "f", Line: 2},
			{Callee: "_.map(xs)", Name: "map", Root: "_", Line: 3},
			{Callee: "local()", Name: "local", Root: "local", Line: 4},
		}}}
	ix := NewIndex(files, Workspace{}, nil)
	r := ix.ResolveCalls("a/x.ts")
	if len(r) != 3 || r[0].Kind != External || r[1].Kind != Unresolved || r[2].Kind != External || r[2].Symbol != "map" {
		t.Errorf("%+v", r)
	}
}

func TestNamespaceImportResolvesMember(t *testing.T) {
	files := []lang.File{
		{Path: "a/x.ts", Imports: []lang.Import{{Module: "./util", Specs: []lang.Spec{{Imported: "*", Local: "util"}}}},
			Calls: []lang.Call{{Callee: "util.format(1)", Name: "format", Root: "util", Line: 3}}},
		{Path: "a/util.ts", Defs: []lang.Def{{Name: "format", Kind: "function", StartLine: 1, EndLine: 4}}},
	}
	r := NewIndex(files, Workspace{}, nil).ResolveCalls("a/x.ts")
	if len(r) != 1 || !r[0].Found || r[0].To != "a/util.ts" {
		t.Errorf("%+v", r)
	}
}

func TestReexportCycleTerminates(t *testing.T) {
	files := []lang.File{
		{Path: "a/one.ts", Exports: []lang.Export{{Name: "*", Original: "*", Module: "./two"}}},
		{Path: "a/two.ts", Exports: []lang.Export{{Name: "*", Original: "*", Module: "./one"}}},
	}
	if _, ok := NewIndex(files, Workspace{}, nil).Lookup("a/one.ts", "nothing"); ok {
		t.Error("found something in a cycle")
	}
}

func TestExportsMapWithConditionsAndBuiltEntry(t *testing.T) {
	read := func(string) ([]byte, error) {
		return []byte(`{"name":"@x/lib","exports":{".":{"types":"./dist/index.d.ts","import":"./dist/index.js"}}}`), nil
	}
	exists := func(p string) bool { return p == "libs/lib/dist/index.ts" || p == "libs/lib/src/index.ts" }
	w := LoadWorkspace([]string{"libs/lib/package.json"}, read, exists)
	if p := w.Packages(); len(p) != 1 || p[0].Entry != "libs/lib/dist/index.ts" {
		t.Errorf("%+v", p)
	}
}

func TestIsTest(t *testing.T) {
	for p, want := range map[string]bool{
		"a/b.test.ts": true, "a/b.spec.tsx": true, "packages/x/test/y.ts": true, "a/__tests__/z.ts": true,
		"a/b.ts": false, "a/latest/b.ts": false, "apps/testing-ui/x.ts": false,
	} {
		if IsTest(p) != want {
			t.Errorf("%s: want %v", p, want)
		}
	}
}

func TestIsTestE2E(t *testing.T) {
	for _, p := range []string{"apps/storefront/e2e/checkout-flow.ts", "a/b.e2e.ts", "a/x.test.ts", "a/__tests__/y.ts"} {
		if !IsTest(p) {
			t.Errorf("%s should be a test file", p)
		}
	}
	if IsTest("apps/storefront/app/route.ts") {
		t.Error("route.ts is not a test file")
	}
}

// A table object, a constant and a type are used without being called. They
// count as uses of the other station.
func TestReferencesCountAsUses(t *testing.T) {
	files := []lang.File{
		{Path: "packages/sessions/src/handlers.ts",
			Imports: []lang.Import{{Module: "@x/db", Specs: []lang.Spec{
				{Imported: "storefrontSessions", Local: "storefrontSessions"},
				{Imported: "AcmeDb", Local: "AcmeDb"},
				{Imported: "getDb", Local: "getDb"},
				{Imported: "unusedThing", Local: "unusedThing"},
			}, Line: 2}},
			Calls: []lang.Call{{Callee: "getDb", Name: "getDb", Root: "getDb", Line: 9}},
			Refs: []lang.Ref{
				{Name: "storefrontSessions", Line: 12, In: "load"},
				{Name: "storefrontSessions", Line: 20, In: "save"},
				{Name: "AcmeDb", Line: 7},
				{Name: "getDb", Line: 9},
			}},
		{Path: "packages/db/src/index.ts",
			Exports: []lang.Export{{Name: "storefrontSessions", Original: "storefrontSessions"}, {Name: "AcmeDb", Original: "AcmeDb"}, {Name: "getDb", Original: "getDb"}},
			Defs:    []lang.Def{{Name: "storefrontSessions", Kind: "const"}, {Name: "AcmeDb", Kind: "type"}, {Name: "getDb", Kind: "function"}}},
	}
	read := func(p string) ([]byte, error) { return []byte(`{"name":"@x/db","main":"./src/index.ts"}`), nil }
	exists := func(p string) bool { return p == "packages/db/src/index.ts" }
	ws := LoadWorkspace([]string{"packages/db/package.json"}, read, exists)
	owner := func(p string) string {
		if strings.HasPrefix(p, "packages/sessions/") {
			return "sessions"
		}
		if strings.HasPrefix(p, "packages/db/") {
			return "db"
		}
		return ""
	}
	ix := NewIndex(files, ws, owner)
	uses := ix.CrossStation()
	if len(uses) != 1 || uses[0].From != "sessions" || uses[0].To != "db" {
		t.Fatalf("uses = %+v", uses)
	}
	var calls, refs []string
	for _, s := range uses[0].Sites {
		if s.Ref {
			refs = append(refs, s.Callee)
		} else {
			calls = append(calls, s.Callee)
		}
	}
	// getDb is called, so it is not repeated as a reference; each other name once.
	if strings.Join(calls, ",") != "getDb" || strings.Join(refs, ",") != "storefrontSessions,AcmeDb" {
		t.Errorf("calls=%v refs=%v", calls, refs)
	}
}
