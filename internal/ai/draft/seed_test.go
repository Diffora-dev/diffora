package draft

import (
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/codeanalysis/verify"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

const seedYAML = `stations:
  - {id: app, name: App, files: ["app/**"]}
  - {id: lib, name: Lib, files: ["lib/**"]}
  - {id: math, name: Math, files: ["math/**"]}
  - {id: plus, name: Plus}
edges:
  - {from: app, to: lib, label: calls lib}   # app/a.ts
  - {from: app, to: plus, label: sends to plus}   # app/p.ts
  - {from: lib, to: app, label: back}   # lib/x.ts
hide: [".diffora/**"]
`

func TestSeedAddsMissingEdgesAndMarksUnbacked(t *testing.T) {
	files := []string{"app/a.ts", "lib/l.ts", "math/m.ts"}
	res := stations.Check(seedYAML, files)
	if res.Errors() != 0 {
		t.Fatalf("fixture: %+v", res.Problems)
	}
	rep := verify.Report{
		Edges: []verify.Edge{
			{From: "app", To: "lib", Line: 7, Status: verify.Solid},
			{From: "app", To: "plus", Line: 8, Status: verify.External},
			{From: "lib", To: "app", Line: 9, Status: verify.Reversed},
		},
		Missing: []verify.Missing{
			{From: "lib", To: "math", Calls: []symbols.Site{
				{File: "lib/l.ts", Line: 3, Symbol: "pointFrom"}, {File: "lib/l.ts", Line: 9, Symbol: "pointFrom"}, {File: "lib/m.ts", Line: 1, Symbol: "clamp"}}},
			{From: "app", To: "math", Package: true, Calls: []symbols.Site{{File: "app/a.ts", Line: 1, Callee: "mathjs"}}},
			{From: "math", To: "app"}, // no sites: skipped
		},
	}
	got, st := Seed(seedYAML, rep)
	if st.Added != 2 || st.Inferred != 2 {
		t.Errorf("stats %+v", st)
	}
	for _, want := range []string{
		"{from: app, to: lib, label: calls lib}   # app/a.ts",         // solid: untouched
		"{from: app, to: plus, label: sends to plus, prov: inferred}", // outside, not checked
		"{from: lib, to: app, label: back, prov: inferred}",           // only used the other way
		`{from: lib, to: math, label: "uses pointFrom, clamp", prov: code}   # lib/l.ts:3`,
		`{from: app, to: math, label: imports mathjs, prov: code}   # app/a.ts:1`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if r := stations.Check(got, files); r.Errors() != 0 {
		t.Errorf("seeded file should check clean: %+v\n%s", r.Problems, got)
	}
	// the new lines come after the existing edges and before hide
	if strings.Index(got, "uses pointFrom") > strings.Index(got, "hide:") || strings.Index(got, "uses pointFrom") < strings.Index(got, "label: back") {
		t.Errorf("wrong place:\n%s", got)
	}
}

func TestSeedLeavesAFileAloneWhenNothingToAdd(t *testing.T) {
	rep := verify.Report{Edges: []verify.Edge{{From: "app", To: "lib", Line: 7, Status: verify.Solid}}}
	if got, st := Seed(seedYAML, rep); got != seedYAML || st != (SeedStats{}) {
		t.Errorf("changed: %+v\n%s", st, got)
	}
}

func TestSeedLabelStaysWithinThirtyCharacters(t *testing.T) {
	m := verify.Missing{From: "a", To: "b", Calls: []symbols.Site{
		{Symbol: "aVeryLongFunctionNameNumberOne"}, {Symbol: "anotherVeryLongFunctionName"}}}
	if l := seedLabel(m); len([]rune(l)) > 30 || l == "" {
		t.Errorf("label %q", l)
	}
}

func TestSeedLabelNamesTheFileForADefaultAndPutsTypesLast(t *testing.T) {
	m := verify.Missing{From: "a", To: "b", Calls: []symbols.Site{
		{Symbol: "default", To: "app/collab/Collab.tsx", Kind: "class"},
		{Symbol: "AppState", Kind: "type"}, {Symbol: "AppState", Kind: "type"}, {Symbol: "AppState", Kind: "type"},
		{Symbol: "t", Kind: "const-function"}, {Symbol: "t", Kind: "const-function"}}}
	if got := seedLabel(m); got != "uses t, Collab" {
		t.Errorf("label %q", got)
	}
	onlyTypes := verify.Missing{Calls: []symbols.Site{{Symbol: "AppState", Kind: "type"}, {Symbol: "Theme", Kind: "type"}}}
	if got := seedLabel(onlyTypes); got != "types AppState, Theme" {
		t.Errorf("label %q", got)
	}
}
