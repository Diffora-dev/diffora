package stationedit

import (
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

const sample = `stations:
  # Shop
  - {id: checkout, name: Checkout,        group: Shop,     files: ["src/checkout/**", "src/pay.py"]}
  - {id: payments, name: "Payments, Inc", group: Shop,     files: ["src/payments/**"]}
  - {id: stripe,   name: Stripe,          group: External}   # no files: outside the repo

edges:
  # who calls whom
  - {from: checkout, to: payments, label: charges card}   # src/checkout/a.py
  - {from: payments, to: stripe}

hide: ["docs/**"]
`

var files = []string{"src/checkout/a.py", "src/pay.py", "src/payments/b.py", "docs/x.md"}

func apply(t *testing.T, o Ops) string {
	t.Helper()
	out, err := Apply(sample, o)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if r := stations.Check(out, files); r.Errors() > 0 {
		t.Fatalf("the result does not pass the checker: %v\n%s", r, out)
	}
	return out
}

func TestRenameAndRegroupKeepCommentsAndColumns(t *testing.T) {
	out := apply(t, Ops{Rename: []Rename{{"checkout", "Cart"}, {"payments", "Money"}}, Regroup: []Regroup{{"stripe", "Outside"}}})
	for _, want := range []string{
		`{id: checkout, name: "Cart",        group: Shop,     files: ["src/checkout/**", "src/pay.py"]}`,
		`name: "Money", group: Shop`,
		`{id: stripe,   name: Stripe,          group: "Outside"}   # no files: outside the repo`,
		"  # Shop\n", "# who calls whom", "# src/checkout/a.py",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestEdgesAreAddedRemovedAndRelabelled(t *testing.T) {
	out := apply(t, Ops{
		Relabel:    []Edge{{From: "checkout", To: "payments", Label: `takes "card"`}, {From: "payments", To: "stripe", Label: "creates charge"}},
		AddEdge:    []Edge{{From: "checkout", To: "stripe", Label: "reports"}},
		RemoveEdge: nil,
	})
	for _, want := range []string{`label: "takes \"card\""}   # src/checkout/a.py`, `{from: payments, to: stripe, label: "creates charge"}`, `{from: checkout, to: stripe, label: "reports"}`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if i, j := strings.Index(out, "to: stripe, label: \"reports\""), strings.Index(out, "hide:"); i < 0 || j < i {
		t.Errorf("the new line should sit with the other edges, before hide:\n%s", out)
	}
	out = apply(t, Ops{RemoveEdge: []Edge{{From: "payments", To: "stripe"}}})
	if strings.Contains(out, "to: stripe") {
		t.Errorf("the line was not removed:\n%s", out)
	}
	if _, err := Apply(sample, Ops{AddEdge: []Edge{{From: "checkout", To: "payments"}}}); err == nil {
		t.Error("a second line between the same two stations should be refused")
	}
	if _, err := Apply(sample, Ops{AddEdge: []Edge{{From: "checkout", To: "ghost"}}}); err == nil {
		t.Error("a line to a station that does not exist should be refused")
	}
}

func TestMovingAFileNeedsItToBeListedByName(t *testing.T) {
	out := apply(t, Ops{Move: []Move{{Path: "src/pay.py", To: "payments"}}})
	if !strings.Contains(out, `files: ["src/checkout/**"]`) || !strings.Contains(out, `["src/payments/**", "src/pay.py"]`) {
		t.Errorf("the claim did not move:\n%s", out)
	}
	if _, err := Apply(sample, Ops{Move: []Move{{Path: "src/checkout/a.py", To: "payments"}}}); err == nil || !strings.Contains(err.Error(), "folder pattern") {
		t.Errorf("a file claimed through a folder pattern cannot be moved: %v", err)
	}
	if _, err := Apply(sample, Ops{Move: []Move{{Path: "src/pay.py", To: "stripe"}}}); err == nil {
		t.Error("an outside station cannot own a file")
	}
	if _, err := Apply(sample, Ops{Move: []Move{{Path: "src/*.py", To: "payments"}}}); err == nil {
		t.Error("a pattern is not a file")
	}
}

func TestMoveRefusesDotDotAndNULPaths(t *testing.T) {
	for _, bad := range []string{"src/../pay.py", "../pay.py", "src/pay\x00.py"} {
		text := strings.Replace(sample, `"src/pay.py"`, `"`+bad+`"`, 1)
		if out, err := Apply(text, Ops{Move: []Move{{Path: bad, To: "payments"}}}); err == nil {
			t.Errorf("moving %q was accepted:\n%s", bad, out)
		}
	}
}

func TestNewStationsAndZones(t *testing.T) {
	// A station outside the repo, in a zone that does not exist yet, and a line to it.
	out := apply(t, Ops{
		AddStation: []Station{{ID: "emails", Name: "Email provider", Group: "Vendors"}},
		AddEdge:    []Edge{{From: "checkout", To: "emails", Label: "sends receipt"}},
	})
	if !strings.Contains(out, `- {id: emails, name: "Email provider", group: "Vendors"}`) {
		t.Errorf("the station is missing:\n%s", out)
	}
	if i, j := strings.Index(out, "id: emails"), strings.Index(out, "edges:"); i < 0 || j < i {
		t.Errorf("the new station should sit with the others, before edges:\n%s", out)
	}
	if !strings.Contains(out, "# no files: outside the repo") || !strings.Contains(out, "# Shop") {
		t.Errorf("comments must stay:\n%s", out)
	}
	// An inside station is written as asked; whether its globs are sound is the checker's call (the server runs it).
	out, err := Apply(sample, Ops{AddStation: []Station{{ID: "new", Name: "New", Group: "Shop", Files: []string{"src/nothing/**", "src/pay.py"}}}})
	if err != nil || !strings.Contains(out, `files: ["src/nothing/**", "src/pay.py"]}`) {
		t.Fatalf("inside station: %v\n%s", err, out)
	}
	if r := stations.Check(out, files); r.Errors() == 0 {
		t.Error("globs that match nothing, or a file another station owns, must not pass the checker")
	}
	for _, bad := range []Station{
		{ID: "Bad Id", Name: "x"}, {ID: "checkout", Name: "dup"}, {ID: "ok", Name: " "},
	} {
		if _, err := Apply(sample, Ops{AddStation: []Station{bad}}); err == nil {
			t.Errorf("station %+v should be refused", bad)
		}
	}
}

func TestUnknownStationIsAnError(t *testing.T) {
	if _, err := Apply(sample, Ops{Rename: []Rename{{"nope", "X"}}}); err == nil {
		t.Error("renaming a station that does not exist should fail")
	}
}

const blockSample = `stations:
  # Shop
  - id: checkout
    name: Checkout   # what the map shows
    group: Shop
    files: [src/checkout/**, src/pay.py]
  - id: payments
    name: "Payments, Inc"
    files: ["src/payments/**"]
  - {id: stripe, name: Stripe, group: External}

edges:
  - {from: checkout, to: payments}
`

var blockFiles = []string{"src/checkout/a.py", "src/pay.py", "src/payments/b.py", "scripts/x.sh"}

func applyTo(t *testing.T, text string, fs []string, o Ops) string {
	t.Helper()
	out, err := Apply(text, o)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if r := stations.Check(out, fs); r.Errors() > 0 {
		t.Fatalf("the result does not pass the checker: %v\n%s", r, out)
	}
	return out
}

func TestBlockStationsAreRenamedAndRegrouped(t *testing.T) {
	out := applyTo(t, blockSample, blockFiles, Ops{
		Rename:  []Rename{{"checkout", "Cart"}},
		Regroup: []Regroup{{"checkout", "Store"}, {"payments", "Money"}},
	})
	for _, want := range []string{
		"  # Shop\n  - id: checkout\n",
		"    name: \"Cart\"   # what the map shows\n",
		"    group: \"Store\"\n    files: [src/checkout/**, src/pay.py]\n",
		"    name: \"Payments, Inc\"\n    files: [\"src/payments/**\"]\n    group: \"Money\"\n  - {id: stripe",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestRegroupToNothingDropsTheGroupKey(t *testing.T) {
	out := apply(t, Ops{Regroup: []Regroup{{"checkout", ""}, {"stripe", ""}}})
	for _, want := range []string{
		`{id: checkout, name: Checkout,     files: ["src/checkout/**", "src/pay.py"]}`,
		`{id: stripe,   name: Stripe}   # no files: outside the repo`,
		"  # Shop\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	out = applyTo(t, blockSample, blockFiles, Ops{Regroup: []Regroup{{"checkout", ""}, {"payments", ""}}})
	want := "  - id: checkout\n    name: Checkout   # what the map shows\n    files: [src/checkout/**, src/pay.py]\n  - id: payments\n    name: \"Payments, Inc\"\n    files: [\"src/payments/**\"]\n"
	if !strings.Contains(out, want) {
		t.Errorf("missing %q in:\n%s", want, out)
	}
	if strings.Contains(out, `group: ""`) {
		t.Errorf("an empty group was written:\n%s", out)
	}
}

func TestBlockStationsTakeMovesClaimsAndLines(t *testing.T) {
	out := applyTo(t, blockSample, blockFiles, Ops{
		Move:    []Move{{Path: "src/pay.py", To: "payments"}},
		Claim:   []Claim{{Paths: []string{"scripts/**"}, To: "checkout"}},
		AddEdge: []Edge{{From: "checkout", To: "stripe"}, {From: "payments", To: "checkout"}},
	})
	for _, want := range []string{
		`    files: ["src/checkout/**", "scripts/**"]`,
		`    files: ["src/payments/**", "src/pay.py"]`,
		"{from: checkout, to: stripe}", "{from: payments, to: checkout}",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	out = applyTo(t, blockSample, blockFiles[:3], Ops{AddStation: []Station{{ID: "emails", Name: "Emails"}}})
	if !strings.Contains(out, "    files: [\"src/payments/**\"]\n  - {id: stripe, name: Stripe, group: External}\n  - {id: emails") {
		t.Errorf("the new station should follow the last one:\n%s", out)
	}
}

const bareSample = `stations:
  - {id: a, name: A, files: [src/a.ts, src/b.ts]}
  - {id: b, name: B, files: ["src/c.ts"]}

edges: []
`

var bareFiles = []string{"src/a.ts", "src/b.ts", "src/c.ts"}

func TestUnquotedItemsMoveAndAreNotClaimedTwice(t *testing.T) {
	out := applyTo(t, bareSample, bareFiles, Ops{Move: []Move{{Path: "src/a.ts", To: "b"}}})
	if !strings.Contains(out, `{id: a, name: A, files: ["src/b.ts"]}`) || !strings.Contains(out, `files: ["src/c.ts", "src/a.ts"]}`) {
		t.Errorf("the claim did not move:\n%s", out)
	}
	out = applyTo(t, bareSample, bareFiles, Ops{Claim: []Claim{{Paths: []string{"src/a.ts"}, To: "a"}}})
	if out != bareSample {
		t.Errorf("claiming a file the station already lists should change nothing:\n%s", out)
	}
}

func TestShapesTheEditorCannotChangeSaySo(t *testing.T) {
	text := `stations:
  - id: a
    name: A
    files:
      - src/a.ts
  - {id: b, name: B, files: ["src/c.ts"]}

edges: []
`
	for _, o := range []Ops{
		{Move: []Move{{Path: "src/a.ts", To: "b"}}},
		{Move: []Move{{Path: "src/c.ts", To: "a"}}},
		{Claim: []Claim{{Paths: []string{"src/x.ts"}, To: "a"}}},
	} {
		_, err := Apply(text, o)
		if err == nil || !strings.Contains(err.Error(), `"a"`) || !strings.Contains(err.Error(), "by hand") ||
			strings.Contains(err.Error(), "there is no station") || strings.Contains(err.Error(), "folder pattern") {
			t.Errorf("%+v: want an error that names station a and says to edit it by hand, got %v", o, err)
		}
	}
	if _, err := Apply(text, Ops{Move: []Move{{Path: "src/a", To: "b"}}}); err == nil || strings.Contains(err.Error(), "by hand") {
		t.Errorf("a path that only starts like one station a lists is no reason to edit a by hand: %v", err)
	}
	out := applyTo(t, text, []string{"src/a.ts", "src/c.ts"}, Ops{Rename: []Rename{{"a", "Apples"}}})
	if !strings.Contains(out, "    name: \"Apples\"\n    files:\n      - src/a.ts\n") {
		t.Errorf("the name should still change:\n%s", out)
	}
}

func TestBlockStationsInAnyKeyOrderOrSingleQuoted(t *testing.T) {
	text := `stations:
  - name: Checkout
    id: checkout
    files: [src/a.ts, src/c.ts]
  - id: 'pay'
    name: Pay
    files: [src/b.ts]

edges: []
`
	fs := []string{"src/a.ts", "src/b.ts", "src/c.ts"}
	out := applyTo(t, text, fs, Ops{
		Rename:  []Rename{{"checkout", "Cart"}, {"pay", "Money"}},
		Regroup: []Regroup{{"checkout", "Shop"}},
		Move:    []Move{{Path: "src/a.ts", To: "pay"}},
		AddEdge: []Edge{{From: "checkout", To: "pay"}},
	})
	for _, want := range []string{
		"  - name: \"Cart\"\n    id: checkout\n    files: [\"src/c.ts\"]\n    group: \"Shop\"\n",
		"  - id: 'pay'\n    name: \"Money\"\n    files: [\"src/b.ts\", \"src/a.ts\"]\n",
		"{from: checkout, to: pay}",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestCommentsInABlockListDoNotBlockAMove(t *testing.T) {
	text := `stations:
  - id: a
    name: A
    files:
      - src/b.ts  # src/a.ts moved to c
  - {id: c, name: C, files: [src/a.ts, src/c.ts]}
  - {id: d, name: D, files: ["src/d.ts"]}

edges: []
`
	out := applyTo(t, text, []string{"src/a.ts", "src/b.ts", "src/c.ts", "src/d.ts"}, Ops{Move: []Move{{Path: "src/a.ts", To: "d"}}})
	if !strings.Contains(out, `{id: d, name: D, files: ["src/d.ts", "src/a.ts"]}`) {
		t.Errorf("the claim did not move:\n%s", out)
	}
}

func TestClaimGivesUnownedFilesToAStation(t *testing.T) {
	withScript := append(append([]string{}, files...), "scripts/backfill.py")
	out, err := Apply(sample, Ops{Claim: []Claim{{Paths: []string{"scripts/**", "scripts/**"}, To: "payments"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `files: ["src/payments/**", "scripts/**"]}`) {
		t.Errorf("the pattern was not added once:\n%s", out)
	}
	if r := stations.Check(out, withScript); r.Errors() > 0 {
		t.Fatalf("the result does not pass the checker: %v\n%s", r, out)
	}
	if !strings.Contains(out, "  # Shop\n") || !strings.Contains(out, "# no files: outside the repo") {
		t.Errorf("comments were lost:\n%s", out)
	}
	// a new station that owns the files is an addStation with files
	out, err = Apply(sample, Ops{AddStation: []Station{{ID: "scripts", Name: "Scripts", Group: "Tooling", Files: []string{"scripts/backfill.py"}}}})
	if err != nil || !strings.Contains(out, `{id: scripts, name: "Scripts", group: "Tooling", files: ["scripts/backfill.py"]}`) {
		t.Errorf("new station: %v\n%s", err, out)
	}
	for _, bad := range []Claim{
		{Paths: []string{"x.py"}, To: "stripe"},
		{Paths: []string{"x.py"}, To: "ghost"},
		{Paths: []string{"../etc/passwd"}, To: "payments"},
		{Paths: []string{`a"b`}, To: "payments"},
		{Paths: nil, To: "payments"},
	} {
		if _, err := Apply(sample, Ops{Claim: []Claim{bad}}); err == nil {
			t.Errorf("claim %+v should be refused", bad)
		}
	}
}

func TestEditsKeepTheRules(t *testing.T) {
	const ruled = `stations:
  - {id: checkout, name: Checkout, files: ["src/checkout/**", "src/pay.py"], rules: [{id: inline, callers: []}]}
  - id: payments
    name: Payments
    group: Shop
    files: ["src/payments/**"]
    rules:
    # who may charge
    - id: only-checkout
      callers: [checkout]
      mode: block
edges:
  - {from: checkout, to: payments}
`
	out, err := Apply(ruled, Ops{
		Rename:     []Rename{{"checkout", "Cart"}, {"payments", "Money"}},
		Regroup:    []Regroup{{"checkout", "Front"}, {"payments", ""}},
		AddEdge:    []Edge{{From: "payments", To: "checkout"}},
		Move:       []Move{{Path: "src/pay.py", To: "payments"}},
		Claim:      []Claim{{Paths: []string{"jobs/**"}, To: "payments"}},
		AddStation: []Station{{ID: "docs", Name: "Docs", Files: []string{"docs/**"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := stations.Check(out, []string{"src/checkout/a.py", "src/pay.py", "src/payments/b.py", "jobs/c.py", "docs/x.md"})
	if res.Errors() > 0 {
		t.Fatalf("%v\n%s", res.Problems, out)
	}
	if len(res.Stations) != 3 || len(res.Stations[0].Rules) != 1 || len(res.Stations[1].Rules) != 1 || !res.Stations[1].Rules[0].Block {
		t.Errorf("rules lost:\n%s", out)
	}
	for _, want := range []string{"rules: [{id: inline, callers: []}]", "    rules:\n    # who may charge\n    - id: only-checkout\n      callers: [checkout]\n      mode: block\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
