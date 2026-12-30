package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

const stationPath = ".diffora/stations.yaml"

const ruledFile = `stations:
  - {id: checkout, name: Checkout, files: ["src/checkout/**"]}
  - {id: billing,  name: Billing,  files: ["src/billing/**"]}
  - id: payments
    name: Payments
    files: ["src/payments/**"]
    rules:
      - {id: only-checkout, callers: [checkout]}
edges: []
hide: ["scripts/**", ".diffora/**"]
`

// reviewRepo commits the base files and returns the repo, on branch "pr".
func reviewRepo(t *testing.T, base map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, base)
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	return dir
}

func commit(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, body := range files {
		write(t, dir, p, body)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "x")
}

type reviewJSON struct {
	Version  int    `json:"version"`
	Outcome  string `json:"outcome"`
	WouldBe  string `json:"wouldBe"`
	Findings []struct {
		ID, Result, Rule, Mode, Station, File, Proof, Clears string
		Line                                                 int
	} `json:"findings"`
	Checked []string `json:"checked"`
	Limits  []string `json:"limits"`
}

func reviewPR(t *testing.T, dir string) (reviewJSON, int) {
	t.Helper()
	var out, errw bytes.Buffer
	code := run([]string{"review", "-C", dir, "-base", "main", "-head", "pr"}, &out, &errw)
	var r reviewJSON
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("exit %d, not JSON (%v)\nstdout: %s\nstderr: %s", code, err, out.String(), errw.String())
	}
	if r.Version != 1 || len(r.Limits) == 0 || !strings.Contains(r.Limits[0], "variables or fields") {
		t.Errorf("version or limits missing: %s", out.String())
	}
	return r, code
}

func baseRepo() map[string]string {
	return map[string]string{
		".diffora/stations.yaml": ruledFile,
		"src/payments/charge.ts": "export function charge() {}\nexport function refund() {}\n",
		"src/checkout/buy.ts":    "export function buy() {}\n",
		"src/billing/run.ts":     "export function bill() {}\n",
	}
}

const callFromBilling = "import { charge } from \"../payments/charge\";\nexport function bill() {\n  charge();\n}\n"

func TestCheckReportsBadRulesWithLines(t *testing.T) {
	good := reviewRepo(t, baseRepo())
	var out, errw bytes.Buffer
	if code := run([]string{"check", "-C", good}, &out, &errw); code != 0 {
		t.Fatalf("exit %d:\n%s%s", code, out.String(), errw.String())
	}
	bad := baseRepo()
	bad[".diffora/stations.yaml"] = strings.Replace(ruledFile,
		"      - {id: only-checkout, callers: [checkout]}\n",
		`      - {callers: [checkout]}
      - {id: a, callers: [checkout]}
      - {id: a, callers: [checkout]}
      - {id: b, callers: [chekout]}
      - {id: c, callers: [checkout], mode: warn}
      - {id: d}
      - {id: e, callers: [], extra: x}
`, 1)
	dir := reviewRepo(t, bad)
	out.Reset()
	if code := run([]string{"check", "-C", dir}, &out, &errw); code != 1 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	for _, want := range []string{
		"line 8   missing-field", "line 10  duplicate-id", "line 11  unresolved-ref",
		"line 12  bad-rule", "line 13  missing-field", "line 14  unknown-key",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("want %q in:\n%s", want, out.String())
		}
	}
}

func TestReviewNoChangesAndNoRules(t *testing.T) {
	dir := reviewRepo(t, baseRepo())
	r, code := reviewPR(t, dir)
	if code != 0 || r.Outcome != "pass" || r.Findings == nil || len(r.Findings) != 0 || r.Checked == nil || len(r.Checked) != 0 {
		t.Errorf("no changes: exit %d %+v", code, r)
	}
	plain := baseRepo()
	plain[".diffora/stations.yaml"] = strings.Replace(ruledFile, "    rules:\n      - {id: only-checkout, callers: [checkout]}\n", "", 1)
	dir = reviewRepo(t, plain)
	commit(t, dir, map[string]string{"src/billing/run.ts": callFromBilling})
	if r, code := reviewPR(t, dir); code != 0 || r.Outcome != "pass" || len(r.Findings) != 0 {
		t.Errorf("no rules: exit %d %+v", code, r)
	}
}

func TestReviewCannotStart(t *testing.T) {
	dir := reviewRepo(t, baseRepo())
	for _, args := range [][]string{
		{"review", "-C", dir},
		{"review", "-C", dir, "-base", "nope"},
		{"review", "-C", dir, "-base", "main", "-head", "nope"},
		{"review", "-C", dir, "-base", "main", "-file", "nope.yaml"},
		{"review", "-C", dir, "-base", "main", "extra"},
	} {
		var out, errw bytes.Buffer
		if code := run(args, &out, &errw); code != 2 || out.Len() > 0 {
			t.Errorf("%v: exit %d, stdout %q", args, code, out.String())
		}
	}
}

// The base has no station file: the PR's own must not be used.
func TestReviewNeverReadsThePRsStationFile(t *testing.T) {
	base := baseRepo()
	delete(base, ".diffora/stations.yaml")
	dir := reviewRepo(t, base)
	commit(t, dir, map[string]string{".diffora/stations.yaml": strings.Replace(ruledFile, "[checkout]}", "[checkout], mode: block}", 1),
		"src/billing/run.ts": callFromBilling})
	write(t, dir, ".diffora/stations.yaml", ruledFile) // nor the one on disk
	// The one finding is the question about the new file, not a broken rule.
	r, code := reviewPR(t, dir)
	if code != 3 || r.WouldBe != "ask" || len(r.Findings) != 1 || r.Findings[0].Result != "ask" {
		t.Errorf("exit %d %+v", code, r)
	}
}
