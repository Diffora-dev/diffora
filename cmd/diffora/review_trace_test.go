//go:build !notreesitter

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var blocking = strings.Replace(ruledFile, "[checkout]}", "[checkout], mode: block}", 1)

func TestReviewForbiddenCall(t *testing.T) {
	for mode, want := range map[string]struct {
		file, outcome string
		code          int
	}{"report": {ruledFile, "pass", 0}, "block": {blocking, "block", 1}} {
		base := baseRepo()
		base[".diffora/stations.yaml"] = want.file
		dir := reviewRepo(t, base)
		commit(t, dir, map[string]string{"src/billing/run.ts": callFromBilling})
		r, code := reviewPR(t, dir)
		if code != want.code || r.Outcome != want.outcome || r.WouldBe != "block" || len(r.Findings) != 1 || !slices.Equal(r.Checked, []string{"only-checkout"}) {
			t.Fatalf("%s: exit %d %+v", mode, code, r)
		}
		f := r.Findings[0]
		if f.ID == "" || f.Result != "block" || f.Rule != "only-checkout" || f.Mode != mode || f.Station != "payments" ||
			f.File != "src/billing/run.ts" || f.Line != 3 || !strings.Contains(f.Proof, "charge") || !strings.Contains(f.Clears, "checkout") {
			t.Errorf("%s: finding %+v", mode, f)
		}
		// The id survives a new commit that moves the line.
		commit(t, dir, map[string]string{"src/billing/run.ts": "// moved\n" + callFromBilling})
		again, _ := reviewPR(t, dir)
		if len(again.Findings) != 1 || again.Findings[0].ID != f.ID || again.Findings[0].Line != 4 {
			t.Errorf("%s: unstable %+v", mode, again.Findings)
		}
	}
}

func TestReviewAllowedCallPasses(t *testing.T) {
	base := baseRepo()
	base[".diffora/stations.yaml"] = blocking
	dir := reviewRepo(t, base)
	commit(t, dir, map[string]string{
		"src/checkout/buy.ts":         "import { charge } from \"../payments/charge\";\nexport function buy() {\n  charge();\n}\n",
		"src/payments/retry.ts":       "import { charge } from \"./charge\";\nexport function retry() {\n  charge();\n}\n",
		"src/billing/run.test.ts":     callFromBilling,
		"src/billing/README.md":       "notes\n",
		"scripts/release-notes.sh":    "echo\n",
		"src/payments/fixtures.json":  "{}\n",
		"src/checkout/styles.css":     "a {}\n",
		"src/billing/legacy/note.txt": "x\n",
	})
	if r, code := reviewPR(t, dir); code != 0 || r.Outcome != "pass" || r.WouldBe != "pass" || len(r.Findings) != 0 {
		t.Errorf("exit %d %+v", code, r)
	}
}

func TestReviewCallAlreadyOnBaseIsAComment(t *testing.T) {
	base := baseRepo()
	base[".diffora/stations.yaml"] = blocking
	base["src/billing/run.ts"] = callFromBilling
	dir := reviewRepo(t, base)
	// The PR edits the calling line, and renames the file.
	commit(t, dir, map[string]string{"src/billing/run.ts": "// edited\n" + callFromBilling})
	r, code := reviewPR(t, dir)
	if code != 0 || r.Outcome != "pass" || r.WouldBe != "pass" || len(r.Findings) != 1 || r.Findings[0].Result != "comment" {
		t.Fatalf("exit %d %+v", code, r)
	}
	gitIn(t, dir, "mv", "src/billing/run.ts", "src/billing/monthly.ts")
	commit(t, dir, nil)
	if r, code := reviewPR(t, dir); code != 0 || len(r.Findings) != 1 || r.Findings[0].Result != "comment" {
		t.Errorf("renamed: exit %d %+v", code, r)
	}
	// A second call beside the old one is new.
	commit(t, dir, map[string]string{"src/billing/monthly.ts": strings.Replace(callFromBilling, "  charge();\n", "  charge();\n  charge();\n", 1)})
	r, code = reviewPR(t, dir)
	if code != 1 || len(r.Findings) != 1 || r.Findings[0].Result != "block" {
		t.Errorf("second call: exit %d %+v", code, r)
	}
}

// Files no station owns, hidden ones included, are not among the allowed callers.
func TestReviewCallFromFileWithNoStation(t *testing.T) {
	for file, module := range map[string]string{"src/jobs/nightly.ts": "../payments", "scripts/nightly.ts": "../src/payments"} {
		base := baseRepo()
		base[".diffora/stations.yaml"] = blocking
		dir := reviewRepo(t, base)
		commit(t, dir, map[string]string{file: strings.Replace(callFromBilling, "../payments", module, 1)})
		if r, code := reviewPR(t, dir); code != 1 || len(r.Findings) != 1 || r.Findings[0].File != file {
			t.Errorf("%s: exit %d %+v", file, code, r)
		}
	}
}

func TestReviewRuleOnAnOutsideStation(t *testing.T) {
	base := baseRepo()
	base[".diffora/stations.yaml"] = strings.Replace(ruledFile, "edges: []",
		"  - {id: stripe, name: Stripe, rules: [{id: stripe-callers, callers: [payments], mode: block}]}\nedges: []", 1)
	dir := reviewRepo(t, base)
	commit(t, dir, map[string]string{"src/billing/run.ts": "import Stripe from \"stripe\";\nexport const s = new Stripe();\n"})
	r, code := reviewPR(t, dir)
	if code != 1 || len(r.Findings) != 1 || r.Findings[0].Rule != "stripe-callers" || r.Findings[0].Line != 1 {
		t.Errorf("exit %d %+v", code, r)
	}
}

func TestReviewBaseRuleJudgesAPRThatDeletesIt(t *testing.T) {
	base := baseRepo()
	base[".diffora/stations.yaml"] = blocking
	dir := reviewRepo(t, base)
	commit(t, dir, map[string]string{
		".diffora/stations.yaml": strings.Replace(ruledFile, "    rules:\n      - {id: only-checkout, callers: [checkout]}\n", "", 1),
		"src/billing/run.ts":     callFromBilling,
	})
	if r, code := reviewPR(t, dir); code != 1 || r.Outcome != "block" {
		t.Errorf("deleted rule: exit %d %+v", code, r)
	}
	// Nor does deleting the whole station file.
	if err := os.Remove(filepath.Join(dir, ".diffora", "stations.yaml")); err != nil {
		t.Fatal(err)
	}
	commit(t, dir, nil)
	if r, code := reviewPR(t, dir); code != 1 || r.Outcome != "block" {
		t.Errorf("deleted file: exit %d %+v", code, r)
	}
}

func TestReviewAsksWhenItCannotRead(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no parser in the ruled station":     {"src/payments/hook.cjs": "export const x = 1\n"},
		"no parser, same language elsewhere": {"src/billing/hook.cjs": "export const x = 1\n"},
		"syntax error":                       {"src/billing/run.ts": "export function bill( {{{\n"},
	} {
		// A question about a rule on report holds nothing up.
		for file, want := range map[string]string{ruledFile: "pass", blocking: "ask"} {
			base := baseRepo()
			base[stationPath] = file
			dir := reviewRepo(t, base)
			commit(t, dir, files)
			r, code := reviewPR(t, dir)
			if code != map[string]int{"pass": 0, "ask": 3}[want] || r.Outcome != want || r.WouldBe != "ask" || len(r.Findings) != 1 ||
				r.Findings[0].Result != "ask" || r.Findings[0].File == "" || len(r.Checked) != 0 {
				t.Errorf("%s: exit %d %+v", name, code, r)
			}
		}
	}
}

func TestReviewAsksWhenTheBaseStationFileIsBroken(t *testing.T) {
	base := baseRepo()
	base[".diffora/stations.yaml"] = strings.Replace(ruledFile, "[checkout]}", "[chekout]}", 1)
	dir := reviewRepo(t, base)
	commit(t, dir, map[string]string{"src/billing/run.ts": callFromBilling})
	if r, code := reviewPR(t, dir); code != 3 || r.Outcome != "ask" {
		t.Errorf("exit %d %+v", code, r)
	}
}

func TestReviewBlockWinsOverAsk(t *testing.T) {
	base := baseRepo()
	base[".diffora/stations.yaml"] = blocking
	dir := reviewRepo(t, base)
	commit(t, dir, map[string]string{"src/billing/run.ts": callFromBilling, "src/payments/hook.cjs": "x\n"})
	if r, code := reviewPR(t, dir); code != 1 || r.Outcome != "block" || len(r.Findings) != 2 {
		t.Errorf("exit %d %+v", code, r)
	}
}

// A PR cannot get past a rule by editing it: the base's rule still blocks, and
// the edit is still asked about.
func TestReviewBrokenAndChangedRuleBlocks(t *testing.T) {
	base := baseRepo()
	base[stationPath] = blocking
	dir := reviewRepo(t, base)
	commit(t, dir, map[string]string{
		"src/billing/run.ts": callFromBilling,
		stationPath:          strings.Replace(ruledFile, "callers: [checkout]", "callers: [checkout, billing]", 1),
	})
	r, code := reviewPR(t, dir)
	if code != 1 || r.Outcome != "block" || len(r.Findings) != 2 || r.Findings[0].Result != "ask" || r.Findings[1].Result != "block" {
		t.Errorf("exit %d %+v", code, r)
	}
}
