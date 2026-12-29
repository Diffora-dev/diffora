package main

import (
	"bytes"
	"strings"
	"testing"
)

// stationPR reviews a PR that only rewrites the station file from before to after.
func stationPR(t *testing.T, before, after string) (reviewJSON, int) {
	t.Helper()
	base := baseRepo()
	base[stationPath] = before
	dir := reviewRepo(t, base)
	commit(t, dir, map[string]string{stationPath: after})
	return reviewPR(t, dir)
}

func edit(t *testing.T, old, new string) string {
	t.Helper()
	if !strings.Contains(ruledFile, old) {
		t.Fatalf("%q is not in the station file", old)
	}
	return strings.Replace(ruledFile, old, new, 1)
}

const onlyCheckout = "      - {id: only-checkout, callers: [checkout]}\n"

// Each want is a station, then words its proof must hold.
func wantAsk(t *testing.T, name string, r reviewJSON, code int, want ...[]string) {
	t.Helper()
	if code != 3 || r.Outcome != "ask" || r.WouldBe != "ask" || len(r.Findings) != len(want) {
		t.Errorf("%s: exit %d %+v", name, code, r)
		return
	}
	for i, w := range want {
		f := r.Findings[i]
		if f.ID == "" || f.Result != "ask" || f.File != stationPath || f.Clears == "" || f.Station != w[0] {
			t.Errorf("%s: finding %+v", name, f)
		}
		for _, s := range w[1:] {
			if !strings.Contains(f.Proof, s) {
				t.Errorf("%s: proof %q lacks %q", name, f.Proof, s)
			}
		}
	}
}

func TestReviewChangedRuleAsks(t *testing.T) {
	for name, c := range map[string]struct {
		new  string
		want []string
	}{
		"added": {onlyCheckout + "      - {id: nobody, callers: []}\n",
			[]string{"payments", "nobody", "from none to", "callers []"}},
		"removed": {"      []\n",
			[]string{"payments", "only-checkout", `callers ["checkout"]`, "to none"}},
		"callers": {"      - {id: only-checkout, callers: [checkout, billing]}\n",
			[]string{"payments", `from callers ["checkout"], mode "report" to callers ["billing","checkout"], mode "report"`}},
		"mode": {"      - {id: only-checkout, callers: [checkout], mode: block}\n",
			[]string{"payments", `mode "report" to`, `mode "block"`}},
	} {
		r, code := stationPR(t, ruledFile, edit(t, onlyCheckout, c.new))
		wantAsk(t, name, r, code, c.want)
	}
}

func TestReviewStationFileAddedDeletedOrUnreadableAsks(t *testing.T) {
	plain := edit(t, "    rules:\n"+onlyCheckout, "")
	for name, after := range map[string]string{"with rules": ruledFile, "without rules": plain} {
		base := baseRepo()
		delete(base, stationPath)
		dir := reviewRepo(t, base)
		commit(t, dir, map[string]string{stationPath: after})
		r, code := reviewPR(t, dir)
		wantAsk(t, "first file "+name, r, code, []string{"", "adds the station file", "before: none"})
		if name == "with rules" && code == 3 && !strings.Contains(r.Findings[0].Proof, "payments/only-checkout") {
			t.Errorf("rules not named: %q", r.Findings[0].Proof)
		}
	}

	dir := reviewRepo(t, baseRepo())
	gitIn(t, dir, "rm", "-q", stationPath)
	commit(t, dir, nil)
	r, code := reviewPR(t, dir)
	wantAsk(t, "deleted", r, code, []string{"", "deletes the station file", "3 stations", "payments/only-checkout", "after: none"})

	for name, after := range map[string]string{
		"bad yaml":    "stations: [\n",
		"unknown key": ruledFile + "surprise: true\n",
		"empty":       "",
	} {
		r, code := stationPR(t, ruledFile, after)
		wantAsk(t, name, r, code, []string{"", "cannot be read"})
	}
	// An old file with errors cannot be compared with.
	r, code = stationPR(t, ruledFile+"surprise: true\n", ruledFile)
	if code != 3 || len(r.Findings) != 2 || !strings.Contains(r.Findings[0].Proof, "cannot be compared") {
		t.Errorf("fixed: exit %d %+v", code, r)
	}
}

// outsideFile adds what the review also reads: an outside station with a rule,
// and the lists that say which files are tests.
const outsideFile = `stations:
  - {id: checkout, name: Checkout, group: shop, files: ["src/checkout/**"]}
  - {id: billing,  name: Billing,  files: ["src/billing/**", "src/invoices/**"]}
  - id: payments
    name: Payments
    files: ["src/payments/**"]
    rules:
      - {id: only-checkout, callers: [checkout]}
  - id: db
    name: Database
    packages: [pg]
    rules:
      - {id: only-payments, callers: [payments]}
  - {id: mail, name: Mail}
edges:
  - {from: checkout, to: payments, label: charges}
hide: ["scripts/**", ".diffora/**"]
tests: ["qa/**"]
not_tests: ["src/testing/**"]
`

func TestReviewChangedOwnershipAsks(t *testing.T) {
	for name, c := range map[string]struct {
		old, new string
		want     [][]string
	}{
		"files": {`["src/billing/**", "src/invoices/**"]`, `["src/billing/**"]`,
			[][]string{{"billing", `from ["src/billing/**","src/invoices/**"] to ["src/billing/**"]`}}},
		"removed": {"  - {id: mail, name: Mail}\n", "",
			[][]string{{"mail", "removed", "Mail"}}},
		"renamed id": {"{id: mail,", "{id: post,",
			[][]string{{"mail", "removed", "Mail"}}},
		"new owner": {"  - {id: mail, name: Mail}\n", "  - {id: mail, name: Mail}\n  - {id: web, name: Web, files: [\"web/**\"]}\n",
			[][]string{{"web", `from none to ["web/**"]`}}},
		"packages": {"[pg]", "[pg-promise]",
			[][]string{{"db", "packages", `from ["pg"] to ["pg-promise"]`}}},
		"hide": {`"scripts/**", `, "",
			[][]string{{"", "hide", `from [".diffora/**","scripts/**"] to [".diffora/**"]`}}},
		"tests": {`["qa/**"]`, `["qa/**", "src/**"]`,
			[][]string{{"", "tests", `from ["qa/**"] to ["qa/**","src/**"]`}}},
		"not_tests": {"not_tests: [\"src/testing/**\"]\n", "",
			[][]string{{"", "not_tests", `from ["src/testing/**"] to []`}}},
	} {
		if !strings.Contains(outsideFile, c.old) {
			t.Fatalf("%s: %q is not in the station file", name, c.old)
		}
		r, code := stationPR(t, outsideFile, strings.Replace(outsideFile, c.old, c.new, 1))
		wantAsk(t, name, r, code, c.want...)
	}
}

func TestReviewHarmlessStationFileChangePasses(t *testing.T) {
	after := `# rewritten: order, spacing, comments, names, groups and edges
tests:     ["qa/**"]
not_tests: ["src/testing/**"]
hide: [".diffora/**", "scripts/**"]
edges: []
stations:
  - id: db
    name: Postgres
    rules:
      - id: only-payments
        mode: report      # the default, now written out
        callers:
          - payments
    packages: [pg]
  - {id: mail, name: Mailer, group: shop}
  - {id: payments, name: Money, files: ["src/payments/**"], rules: [{id: only-checkout, callers: [checkout]}]}
  - {id: billing,  name: Billing,  files: ["src/invoices/**", "src/billing/**"]}
  - {id: checkout, name: Checkout, files: ["src/checkout/**"]}
  - {id: search, name: Search}
`
	if r, code := stationPR(t, outsideFile, after); code != 0 || r.Outcome != "pass" || len(r.Findings) != 0 {
		t.Errorf("exit %d %+v", code, r)
	}
}

// Only the PR's own change counts, not what the base branch did since.
func TestReviewBaseMovingOnDoesNotAsk(t *testing.T) {
	dir := reviewRepo(t, baseRepo())
	commit(t, dir, map[string]string{"src/billing/README.md": "notes\n"})
	gitIn(t, dir, "checkout", "-q", "main")
	commit(t, dir, map[string]string{stationPath: edit(t, "callers: [checkout]", "callers: [checkout, billing]")})
	gitIn(t, dir, "checkout", "-q", "pr")
	var out, errw bytes.Buffer
	if code := run([]string{"review", "-C", dir, "-base", "main", "-head", "pr"}, &out, &errw); code == 2 || strings.Contains(out.String(), "station file") {
		t.Errorf("exit %d:\n%s%s", code, out.String(), errw.String())
	}
}
