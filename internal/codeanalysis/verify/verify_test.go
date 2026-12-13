package verify

import (
	"testing"

	"github.com/Diffora-dev/diffora/internal/codeanalysis/scan"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

func site(f string, l int) []symbols.Site { return []symbols.Site{{File: f, Line: l, Callee: "x"}} }

func TestClassify(t *testing.T) {
	sr := stations.Result{
		Stations: []stations.Station{
			{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"}, {ID: "f"}, {ID: "ext", Outside: true},
		},
		Edges: []stations.Edge{
			{From: "a", To: "b"},   // calls
			{From: "a", To: "c"},   // import only
			{From: "a", To: "d"},   // declared only
			{From: "a", To: "ext"}, // outside
			{From: "a", To: "e"},   // reverse calls only
			{From: "a", To: "f"},   // nothing
		},
	}
	uses := []symbols.Use{
		{From: "a", To: "b", Sites: site("a/1.ts", 3)},
		{From: "e", To: "a", Sites: site("e/1.ts", 9)},
		{From: "b", To: "c", Sites: site("b/1.ts", 4)},
	}
	imps := []symbols.Use{{From: "a", To: "c", Sites: site("a/2.ts", 1)}}
	decl := []scan.Declared{{From: "a", To: "d", File: "a/package.json", Dep: "@x/d"}, {From: "a", To: "d", File: "a/package.json", Dep: "@x/d2"}}

	sr.Stations = append(sr.Stations, stations.Station{ID: "s3", Outside: true})
	sr.Edges = append(sr.Edges, stations.Edge{From: "a", To: "s3"})
	out := []scan.OutsideUse{{From: "a", To: "s3", Sites: site("a/3.ts", 2), Guessed: true}}
	r := Run(sr, Inputs{Uses: uses, Imports: imps, Declared: decl, Outside: out})
	want := []Status{Solid, Imported, Declared, External, Reversed, Unproven, Package}
	for i, w := range want {
		if r.Edges[i].Status != w {
			t.Errorf("edge %s->%s: got %s, want %s", r.Edges[i].From, r.Edges[i].To, r.Edges[i].Status, w)
		}
	}
	if len(r.Edges[2].Manifests) != 1 {
		t.Errorf("manifest listed twice: %v", r.Edges[2].Manifests)
	}
	r2 := Run(stations.Result{Stations: sr.Stations}, Inputs{Outside: out})
	if len(r2.Missing) != 1 || !r2.Missing[0].Package {
		t.Errorf("an outside import with no listed edge should be missing: %+v", r2.Missing)
	}
	if len(r.Missing) != 2 {
		t.Fatalf("missing = %+v", r.Missing)
	}
	// e->a is the reverse of the listed a->e; b->c is simply missing.
	got := map[string]bool{}
	for _, m := range r.Missing {
		got[m.From+">"+m.To] = m.Reverse
	}
	if !got["e>a"] || got["b>c"] {
		t.Errorf("reverse flags wrong: %v", got)
	}
	if r.Count(Solid) != 1 {
		t.Errorf("Count(Solid) = %d", r.Count(Solid))
	}
}

func TestAsserted(t *testing.T) {
	sr := stations.Result{
		Stations: []stations.Station{{ID: "a"}, {ID: "b"}, {ID: "c"}},
		Edges: []stations.Edge{
			{From: "a", To: "b", Prov: "asserted"}, // nothing in code
			{From: "a", To: "c", Prov: "asserted"}, // code backs it now
		},
	}
	uses := []symbols.Use{{From: "a", To: "c", Sites: site("a/1.ts", 3)}}
	r := Run(sr, Inputs{Uses: uses})
	if r.Edges[0].Status != Asserted || r.Edges[0].NowProven {
		t.Errorf("a->b: %+v", r.Edges[0])
	}
	if r.Edges[1].Status != Solid || !r.Edges[1].NowProven {
		t.Errorf("a->c: %+v", r.Edges[1])
	}
}
