package match

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

const src = `stations:
  - {id: payments, name: Payments, files: ["src/payments/**"]}
  - {id: api,      name: API,      files: ["src/api/**"]}
  - {id: stripe,   name: Stripe}
edges:
  - {from: payments, to: stripe, label: creates charge}
hide: ["docs/**", "**/*.lock"]
`

var repoFiles = []string{"src/payments/a.py", "src/api/b.py", "docs/x.md", "yarn.lock"}

func mustMatch(t *testing.T, changes []repo.Change) Report {
	t.Helper()
	res := stations.Check(src, repoFiles)
	if res.Errors() > 0 {
		t.Fatalf("fixture invalid: %v", res.Problems)
	}
	r, err := Match(res, changes)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestMatchBuckets(t *testing.T) {
	r := mustMatch(t, []repo.Change{
		{Path: "src/payments/z.py", Status: "M"},
		{Path: "src/payments/a.py", Status: "A"},
		{Path: "src/api/b.py", Status: "D"},
		{Path: "docs/x.md", Status: "M"},
		{Path: "yarn.lock", Status: "M"},
		{Path: "scripts/new.sh", Status: "A"},
	})
	if r.Total != 6 || r.Hidden != 2 {
		t.Errorf("total %d hidden %d", r.Total, r.Hidden)
	}
	if len(r.HiddenFiles) != 2 || r.HiddenFiles[0].Path != "docs/x.md" || r.HiddenFiles[1].Path != "yarn.lock" {
		t.Errorf("hidden files: %+v", r.HiddenFiles)
	}
	if len(r.Stations) != 3 || len(r.Edges) != 1 || r.Edges[0].Label != "creates charge" {
		t.Errorf("stations/edges: %+v %+v", r.Stations, r.Edges)
	}
	pay := r.Stations[0]
	if len(pay.Changes) != 2 || pay.Changes[0].Path != "src/payments/a.py" {
		t.Errorf("payments (sorted): %+v", pay.Changes)
	}
	if len(r.Stations[1].Changes) != 1 || r.Stations[1].Changes[0].Status != "D" {
		t.Errorf("api: %+v", r.Stations[1].Changes)
	}
	if len(r.Stations[2].Changes) != 0 {
		t.Error("outside-repo station got files")
	}
	if len(r.Unowned) != 1 || r.Unowned[0].Path != "scripts/new.sh" {
		t.Errorf("unowned: %+v", r.Unowned)
	}
	if lit := r.Lit(); len(lit) != 2 || lit[0].ID != "payments" || lit[1].ID != "api" {
		t.Errorf("lit: %+v", lit)
	}
}

func TestNoChanges(t *testing.T) {
	r := mustMatch(t, nil)
	if len(r.Lit()) != 0 || r.Total != 0 || r.Unowned == nil || r.Ambiguous == nil {
		t.Errorf("%+v", r)
	}
}

func TestDeletedFileClaimedTwice(t *testing.T) {
	// A file that no longer exists is not checked for double claims, so two
	// overlapping globs can both match it.
	res := stations.Result{Stations: []stations.Station{
		{ID: "a", Name: "A", Files: []string{"src/**"}},
		{ID: "b", Name: "B", Files: []string{"src/old/**"}},
	}}
	r, err := Match(res, []repo.Change{{Path: "src/old/gone.go", Status: "D"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Ambiguous) != 1 || len(r.Ambiguous[0].Stations) != 2 || len(r.Lit()) != 0 {
		t.Errorf("%+v", r)
	}
}

func TestNoEdgesIsEmptyListInJSON(t *testing.T) {
	res := stations.Check("stations:\n  - {id: a, name: A, files: [\"a/**\"]}\nedges: []\n", []string{"a/x"})
	rep, err := Match(res, []repo.Change{{Path: "a/x", Status: "M"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rep)
	if !strings.Contains(string(b), `"edges":[]`) {
		t.Errorf("edges not an empty list: %s", b)
	}
}

func TestApplyVerifyMarksStatusAndLitGaps(t *testing.T) {
	r := Report{Edges: []Edge{{From: "a", To: "b"}, {From: "b", To: "c"}},
		Unlisted: []Lit{{From: "a", To: "c", Total: 1, Why: []Why{{Kind: "callee"}}}, {From: "x", To: "y", Total: 2}}}
	r.ApplyVerify([]Verdict{{From: "b", To: "c", Status: "declared", Prov: "asserted"}},
		[]Gap{{From: "a", To: "c", Total: 3}, {From: "q", To: "r"}})
	if !r.Verified || r.Edges[1].Status != "declared" || r.Edges[1].Prov != "asserted" || r.Edges[0].Status != "" {
		t.Errorf("%+v", r.Edges)
	}
	if len(r.Missing) != 3 || !r.Missing[0].Lit || r.Missing[0].Total != 3 || r.Missing[0].WhyTotal != 1 || r.Missing[1].Lit || !r.Missing[2].Lit || r.Missing[2].From != "x" {
		t.Errorf("%+v", r.Missing)
	}
}

func TestMatchFlagsTestFiles(t *testing.T) {
	res := stations.Result{Stations: []stations.Station{{ID: "a", Name: "A", Files: []string{"a/**"}}}}
	rep, err := Match(res, []repo.Change{{Path: "a/x.ts", Status: "M"}, {Path: "a/x.test.ts", Status: "A"}})
	if err != nil {
		t.Fatal(err)
	}
	cs := rep.Stations[0].Changes
	if len(cs) != 2 || !cs[0].Test || cs[0].Path != "a/x.test.ts" || cs[1].Test {
		t.Errorf("%+v", cs)
	}
}

func TestMatchUsesTheRepoTestSetting(t *testing.T) {
	res := stations.Result{
		Stations: []stations.Station{{ID: "a", Name: "A", Files: []string{"a/**"}}},
		Tests:    []string{"a/helpers/**"},
		NotTests: []string{"a/e2e/**"},
	}
	files := []string{"a/x.ts", "a/helpers/h.ts", "a/e2e/app.ts"}
	rep, err := Match(res, []repo.Change{{Path: "a/x.ts", Status: "M"}, {Path: "a/helpers/h.ts", Status: "M"}, {Path: "a/e2e/app.ts", Status: "M"}})
	if err != nil {
		t.Fatal(err)
	}
	test := map[string]bool{}
	for _, c := range rep.Stations[0].Changes {
		test[c.Path] = c.Test
	}
	if test["a/x.ts"] || !test["a/helpers/h.ts"] || test["a/e2e/app.ts"] {
		t.Errorf("%v", test)
	}
	rep, _ = Match(res, []repo.Change{{Path: "a/x.ts", Status: "M"}})
	if err := rep.ApplyFiles(res, files); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rep.Stations[0].Unchanged, ","); got != "a/e2e/app.ts" {
		t.Errorf("unchanged: %q", got)
	}
}

func TestApplyFilesListsUnchangedCodeFiles(t *testing.T) {
	files := []string{"src/payments/a.py", "src/payments/b.py", "src/payments/b.test.py", "src/api/c.py", "docs/x.md", "yarn.lock", "README.md"}
	res := stations.Check(src, files)
	r, err := Match(res, []repo.Change{{Path: "src/payments/a.py", Status: "M"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ApplyFiles(res, files); err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, s := range r.Stations {
		got[s.ID] = s.Unchanged
	}
	// a.py is changed, b.test.py is a test, docs and the lock file are hidden, README is unowned
	if strings.Join(got["payments"], ",") != "src/payments/b.py" {
		t.Errorf("payments: %v", got["payments"])
	}
	if strings.Join(got["api"], ",") != "src/api/c.py" {
		t.Errorf("api: %v", got["api"])
	}
	if len(got["stripe"]) != 0 {
		t.Errorf("outside station should list none: %v", got["stripe"])
	}
}

func TestApplyBeforeMarksWhatTheBaseHad(t *testing.T) {
	r := Report{
		Edges:   []Edge{{From: "a", To: "b", Status: "solid"}, {From: "a", To: "c", Status: "solid"}},
		Missing: []Gap{{From: "b", To: "c"}, {From: "c", To: "a"}},
	}
	r.ApplyBefore([]Verdict{{From: "a", To: "b", Status: "solid"}, {From: "a", To: "c", Status: "unproven"}}, []Gap{{From: "b", To: "c"}})
	if !r.BeforeKnown || r.Edges[0].Before != "solid" || r.Edges[1].Before != "unproven" {
		t.Errorf("edges = %+v", r.Edges)
	}
	if !r.Missing[0].Before || r.Missing[1].Before {
		t.Errorf("gaps = %+v", r.Missing)
	}
}
