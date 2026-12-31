package stations

import (
	"strings"
	"testing"
)

const valid = `stations:
  - {id: checkout, name: Checkout, files: ["src/checkout/**"]}
  - {id: payments, name: Payments, files: ["src/payments/**"]}
  - {id: emails,   name: Emails,   files: ["src/emails/**"]}
  - {id: stripe,   name: Stripe}            # no files = outside the repo

edges:
  - {from: checkout, to: payments, label: charges card}
  - {from: payments, to: stripe,   label: creates charge}
  - {from: checkout, to: emails,   label: sends receipt}

hide: [".github/**", "docs/**"]             # not part of the system
`

var repoFiles = []string{
	"src/checkout/cart.py",
	"src/payments/refund.py",
	"src/payments/stripe_client.py",
	"src/emails/templates/refund.html",
	".github/workflows/ci.yml",
	"docs/readme.md",
}

func codes(r Result) map[string]int {
	m := map[string]int{}
	for _, p := range r.Problems {
		m[p.Code]++
	}
	return m
}

func TestValid(t *testing.T) {
	r := Check(valid, repoFiles)
	if len(r.Problems) != 0 {
		t.Fatalf("unexpected problems: %+v", r.Problems)
	}
	if len(r.Stations) != 4 || len(r.Edges) != 3 {
		t.Errorf("stations=%d edges=%d", len(r.Stations), len(r.Edges))
	}
	if !r.Stations[3].Outside || r.Stations[0].Outside {
		t.Error("outside flag wrong")
	}
}

func TestDuplicateKeyIsTheOnlyProblem(t *testing.T) {
	src := `stations:
  - id: a
    id: b
    name: A
  - id: c
    name: C
edges:
  - {from: a, to: c, label: calls}
`
	r := Check(src, nil)
	if len(r.Problems) != 1 || r.Problems[0].Code != "duplicate-key" || r.Problems[0].Line != 3 {
		t.Fatalf("problems: %+v", r.Problems)
	}
	if len(r.Stations) != 2 || len(r.Edges) != 1 {
		t.Errorf("stations=%d edges=%d", len(r.Stations), len(r.Edges))
	}
}

func TestCoverage(t *testing.T) {
	files := append([]string{"src/refunds/new.py", "README.md"}, repoFiles...)
	r := Check(valid, files)
	if got := codes(r)["unowned-file"]; got != 2 {
		t.Errorf("unowned-file = %d, want 2", got)
	}
	if r.Errors() != 0 {
		t.Errorf("unowned files must be warnings, got errors: %+v", r.Problems)
	}
}

func TestTestsLists(t *testing.T) {
	r := Check(valid+"tests: [\"spec_helpers/**\"]\nnot_tests: [\"e2e/**\"]\n", repoFiles)
	if len(r.Problems) != 0 {
		t.Fatalf("unexpected problems: %+v", r.Problems)
	}
	if strings.Join(r.Tests, ",") != "spec_helpers/**" || strings.Join(r.NotTests, ",") != "e2e/**" {
		t.Errorf("tests=%v not_tests=%v", r.Tests, r.NotTests)
	}
	for _, key := range []string{"tests", "not_tests"} {
		r := Check(valid+key+": [\"/e2e/**\"]\n", repoFiles)
		if codes(r)["bad-glob"] != 1 || r.Errors() != 1 {
			t.Errorf("%s: want one bad-glob error, got %+v", key, r.Problems)
		}
	}
}

func TestDoubleClaimedAndEmpty(t *testing.T) {
	src := strings.Replace(valid, `files: ["src/emails/**"]`, `files: ["src/emails/**", "src/payments/*"]`, 1)
	r := Check(src, repoFiles)
	if got := codes(r)["double-claimed-file"]; got != 2 {
		t.Errorf("double-claimed-file = %d, want 2: %+v", got, r.Problems)
	}
	r = Check(strings.Replace(valid, `src/checkout/**`, `src/nothing/**`, 1), repoFiles)
	if codes(r)["empty-station"] != 1 {
		t.Errorf("want empty-station: %+v", r.Problems)
	}
	// the checkout file is now unowned too
	if codes(r)["unowned-file"] != 1 {
		t.Errorf("want one unowned-file: %+v", r.Problems)
	}
}

func TestNestedStationNeedsOuterGlobToStopShort(t *testing.T) {
	src := `stations:
  - {id: app,    name: App,    files: ["src/app/*", "src/app/api/**"]}
  - {id: search, name: Search, files: ["src/app/search/**"]}
edges:
  - {from: app, to: search}
`
	files := []string{"src/app/main.kt", "src/app/api/r.kt", "src/app/search/s.kt"}
	if r := Check(src, files); len(r.Problems) != 0 {
		t.Errorf("unexpected: %+v", r.Problems)
	}
	bad := strings.Replace(src, `"src/app/*", "src/app/api/**"`, `"src/app/**"`, 1)
	if r := Check(bad, files); codes(r)["double-claimed-file"] != 1 {
		t.Errorf("want one double claim: %+v", r.Problems)
	}
}

func TestOwner(t *testing.T) {
	r := Check(`stations:
  - {id: a,   name: A,   files: ["src/**", "gen/**"]}
  - {id: b,   name: B,   files: ["src/old/**"]}
  - {id: ext, name: Ext}
edges: []
hide: ["gen/**"]
`, []string{"src/a.go"})
	for _, c := range []struct {
		path, id string
		hidden   bool
	}{
		{"src/a.go", "a", false},
		{"src/deleted.go", "a", false},
		{"src/old/gone.go", "", false},
		{"gen/claimed.go", "", true},
		{"README.md", "", false},
		{"ext", "", false},
	} {
		if id, hidden := r.Owner(c.path); id != c.id || hidden != c.hidden {
			t.Errorf("Owner(%s) = %q, %v; want %q, %v", c.path, id, hidden, c.id, c.hidden)
		}
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		name, src, code string
		level           Level
	}{
		{"unknown top key", valid + "extra: 1\n", "unknown-key", Error},
		{"unknown station key", strings.Replace(valid, "name: Stripe}", "name: Stripe, does: x}", 1), "unknown-key", Error},
		{"unknown edge key", strings.Replace(valid, "label: sends receipt}", "label: sends receipt, flow: x}", 1), "unknown-key", Error},
		{"duplicate id", strings.Replace(valid, "id: emails", "id: payments", 1), "duplicate-id", Error},
		{"bad slug", strings.Replace(valid, "id: emails", "id: Emails_", 1), "bad-slug", Error},
		{"long name", strings.Replace(valid, "name: Emails", "name: "+strings.Repeat("x", 29), 1), "bad-name", Error},
		{"missing name", strings.Replace(valid, "name: Stripe", "", 1), "missing-field", Error},
		{"unresolved ref", strings.Replace(valid, "to: stripe", "to: strpe", 1), "unresolved-ref", Error},
		{"self loop", strings.Replace(valid, "to: payments, label: charges card", "to: checkout", 1), "self-loop", Error},
		{"missing from", strings.Replace(valid, "from: checkout, to: emails", "to: emails", 1), "bad-edge", Error},
		{"long label", strings.Replace(valid, "sends receipt", strings.Repeat("y", 31), 1), "bad-edge", Error},
		{"empty label", strings.Replace(valid, "label: sends receipt", `label: ""`, 1), "bad-edge", Error},
		{"duplicate edge", valid[:strings.Index(valid, "hide:")-1] + "  - {from: checkout, to: emails, label: sends receipt}\n", "duplicate-edge", Warning},
		{"conflicting edge", valid[:strings.Index(valid, "hide:")-1] + "  - {from: checkout, to: emails, label: other}\n", "conflicting-edge", Error},
		{"bad glob", strings.Replace(valid, "src/checkout/**", "/src/checkout/**", 1), "bad-glob", Error},
		{"folder glob", strings.Replace(valid, "src/checkout/**", "src/checkout/", 1), "bad-glob", Error},
		{"unmatchable glob", strings.Replace(valid, "src/checkout/**", "./src/checkout/**", 1), "bad-glob", Error},
		{"empty files", strings.Replace(valid, `files: ["src/emails/**"]`, "files: []", 1), "bad-shape", Error},
		{"empty group", strings.Replace(valid, "name: Stripe}", `name: Stripe, group: ""}`, 1), "bad-group", Error},
		{"long group", strings.Replace(valid, "name: Stripe}", "name: Stripe, group: "+strings.Repeat("g", 29)+"}", 1), "bad-group", Error},
		{"similar group", strings.Replace(strings.Replace(valid, "name: Stripe}", "name: Stripe, group: external}", 1), "name: Emails,", "name: Emails, group: External,", 1), "similar-group", Warning},
		{"reserved group exact", strings.Replace(valid, "name: Stripe}", "name: Stripe, group: Unowned}", 1), "reserved-group", Warning},
		{"reserved group lowercase", strings.Replace(valid, "name: Stripe}", "name: Stripe, group: unowned}", 1), "reserved-group", Warning},
		{"reserved group uppercase", strings.Replace(valid, "name: Stripe}", "name: Stripe, group: UNOWNED}", 1), "reserved-group", Warning},
		{"orphan", strings.Replace(valid, "  - {from: checkout, to: emails,   label: sends receipt}\n", "", 1), "orphan-station", Warning},
		{"missing stations", "edges: []\n", "missing-field", Error},
		{"missing edges", "stations:\n  - {id: a, name: A, files: [\"a/**\"]}\n", "missing-field", Error},
		{"duplicate key", "stations: []\nstations: []\nedges: []\n", "duplicate-key", Error},
		{"bad yaml", "stations: [\n", "bad-yaml", Error},
	}
	for _, c := range cases {
		r := Check(c.src, repoFiles)
		found := false
		for _, p := range r.Problems {
			if p.Code == c.code && p.Level == c.level {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want %s (%s), got %+v", c.name, c.code, c.level, r.Problems)
		}
	}
}

func TestReservedGroupIsWarningOnly(t *testing.T) {
	for _, name := range []string{"Unowned", "unowned", "UNOWNED"} {
		src := strings.Replace(valid, "name: Stripe}", "name: Stripe, group: "+name+"}", 1)
		r := Check(src, repoFiles)
		if r.Errors() != 0 {
			t.Errorf("group %q should warn, not error: %+v", name, r.Problems)
		}
		var warned bool
		for _, p := range r.Problems {
			if p.Code == "reserved-group" && p.Level == Warning {
				warned = true
			}
		}
		if !warned {
			t.Errorf("group %q missing reserved-group warning: %+v", name, r.Problems)
		}
	}
}

func TestEmptyEdgesAllowed(t *testing.T) {
	src := "stations:\n  - {id: a, name: A, files: [\"a/**\"]}\nedges: []\n"
	r := Check(src, []string{"a/x"})
	if r.Errors() != 0 {
		t.Errorf("unexpected errors: %+v", r.Problems)
	}
	src = "stations:\n  - {id: a, name: A, files: [\"a/**\"]}\nedges:\n"
	if r := Check(src, []string{"a/x"}); r.Errors() != 0 {
		t.Errorf("bare edges: key should count as empty: %+v", r.Problems)
	}
}

func TestTodoCount(t *testing.T) {
	src := "# TODO(confirm): is this right?\n" + valid + "# TODO(confirm): another\n"
	if got := Check(src, repoFiles).TodoCount; got != 2 {
		t.Errorf("TodoCount = %d, want 2", got)
	}
}

func TestNoFileListSkipsCoverage(t *testing.T) {
	r := Check(valid, nil)
	if len(r.Problems) != 0 {
		t.Errorf("unexpected: %+v", r.Problems)
	}
}

func TestGroupParsed(t *testing.T) {
	src := strings.Replace(valid, "name: Stripe}", "name: Stripe, group: External}", 1)
	r := Check(src, repoFiles)
	if r.Errors() > 0 {
		t.Fatalf("unexpected errors: %+v", r.Problems)
	}
	for _, st := range r.Stations {
		want := ""
		if st.ID == "stripe" {
			want = "External"
		}
		if st.Group != want {
			t.Errorf("%s: group %q, want %q", st.ID, st.Group, want)
		}
	}
}

func TestPackagesOnOutsideStation(t *testing.T) {
	src := strings.Replace(valid, "name: Stripe}", `name: Stripe, packages: [stripe, "@stripe/stripe-js"]}`, 1)
	r := Check(src, repoFiles)
	if r.Errors() > 0 {
		t.Fatalf("unexpected errors: %+v", r.Problems)
	}
	for _, st := range r.Stations {
		if st.ID == "stripe" && len(st.Packages) != 2 {
			t.Errorf("packages = %v", st.Packages)
		}
	}
}

func TestPackagesOnInsideStationAllowed(t *testing.T) {
	src := strings.Replace(valid, `files: ["src/emails/**"]`, `files: ["src/emails/**"], packages: [react-email]`, 1)
	r := Check(src, repoFiles)
	if r.Errors() > 0 {
		t.Fatalf("unexpected errors: %+v", r.Problems)
	}
	for _, st := range r.Stations {
		if st.ID == "emails" && len(st.Packages) != 1 {
			t.Errorf("packages = %v", st.Packages)
		}
	}
}

func TestBadPackagesEntry(t *testing.T) {
	src := strings.Replace(valid, "name: Stripe}", `name: Stripe, packages: ["two words"]}`, 1)
	r := Check(src, repoFiles)
	found := false
	for _, p := range r.Problems {
		if p.Code == "bad-packages" {
			found = true
		}
	}
	if !found {
		t.Errorf("want bad-packages: %+v", r.Problems)
	}
}

func TestProvKey(t *testing.T) {
	ok := strings.Replace(valid, "{from: checkout, to: emails,   label: sends receipt}", "{from: checkout, to: emails,   label: sends receipt, prov: asserted}", 1)
	r := Check(ok, repoFiles)
	if r.Errors() > 0 {
		t.Fatalf("unexpected errors: %+v", r.Problems)
	}
	n := 0
	for _, e := range r.Edges {
		if e.Prov == "asserted" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("asserted edges = %d", n)
	}
	bad := strings.Replace(valid, "label: sends receipt}", "label: sends receipt, prov: maybe}", 1)
	rb := Check(bad, repoFiles)
	found := false
	for _, p := range rb.Problems {
		if p.Code == "bad-prov" && p.Level == Error {
			found = true
		}
	}
	if !found {
		t.Errorf("want bad-prov: %+v", rb.Problems)
	}
}
