package symbols

import (
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

func testsFrom(t *testing.T, extra string) func(string) bool {
	t.Helper()
	res := stations.Check("stations:\n  - {id: a, name: A, files: [\"**\"]}\nedges: []\n"+extra, nil)
	if res.Errors() > 0 {
		t.Fatalf("station file: %+v", res.Problems)
	}
	return func(p string) bool { return res.IsTest(p, IsTest) }
}

func TestTestsListAddsToBuiltInRules(t *testing.T) {
	isTest := testsFrom(t, "tests: [\"spec_helpers/**\"]\n")
	for p, want := range map[string]bool{"spec_helpers/x.go": true, "foo_test.go": true, "app/x.go": false} {
		if isTest(p) != want {
			t.Errorf("%s: want %v", p, want)
		}
	}
}

func TestNotTestsWinsOverEverything(t *testing.T) {
	isTest := testsFrom(t, "tests: [\"e2e/helpers/**\"]\nnot_tests: [\"e2e/**\"]\n")
	for p, want := range map[string]bool{"e2e/app.go": false, "e2e/helpers/h.go": false, "foo_test.go": true} {
		if isTest(p) != want {
			t.Errorf("%s: want %v", p, want)
		}
	}
}

func TestNoTestsSettingIsBuiltInRules(t *testing.T) {
	isTest := testsFrom(t, "")
	var ix Index
	for _, p := range []string{"a/b.test.ts", "a/b.ts", "e2e/x.ts"} {
		if isTest(p) != IsTest(p) || ix.IsTest(p) != IsTest(p) {
			t.Errorf("%s differs from IsTest", p)
		}
	}
}

func TestIndexUsesTheRepoTestSetting(t *testing.T) {
	ix, _ := fixture()
	ix.SetTests(testsFrom(t, "tests: [\"apps/landing/**\"]\nnot_tests: [\"**/route.test.ts\"]\n"))
	pairs := func(uses []Use) map[string]int {
		m := map[string]int{}
		for _, u := range uses {
			m[u.From+">"+u.To] = len(u.Sites)
		}
		return m
	}
	if got := pairs(ix.CrossStation()); len(got) != 1 || got["storefront>notifications"] != 2 {
		t.Errorf("cross-station: %v", got)
	}
	if got := pairs(ix.CrossImports()); len(got) != 1 || got["storefront>notifications"] != 2 {
		t.Errorf("imports: %v", got)
	}
}

func TestOutsidePackagesUseTheRepoTestSetting(t *testing.T) {
	ix := NewIndex([]lang.File{{Path: "tools/seed.ts", Imports: []lang.Import{{Module: "pg"}}}}, Workspace{}, func(string) string { return "tools" })
	if len(ix.ExternalImports()) != 1 {
		t.Fatal("fixture: want one outside import")
	}
	ix.SetTests(testsFrom(t, "tests: [\"tools/**\"]\n"))
	if got := ix.ExternalImports(); len(got) != 0 {
		t.Errorf("a test file's outside import still counts: %+v", got)
	}
}
