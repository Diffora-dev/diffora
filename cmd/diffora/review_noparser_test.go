//go:build notreesitter

package main

import "testing"

func TestReviewWithoutAParserAsks(t *testing.T) {
	for _, file := range []string{"src/payments/charge.ts", "src/payments/README.md", "src/billing/run.ts"} {
		dir := reviewRepo(t, baseRepo())
		commit(t, dir, map[string]string{file: "changed\n"})
		if r, code := reviewPR(t, dir); code != 0 || r.WouldBe != "ask" || len(r.Checked) != 0 {
			t.Errorf("%s: exit %d %+v", file, code, r)
		}
	}
	dir := reviewRepo(t, baseRepo())
	commit(t, dir, map[string]string{"src/billing/README.md": "changed\n"})
	if r, code := reviewPR(t, dir); code != 0 || r.Outcome != "pass" {
		t.Errorf("docs outside the ruled station: exit %d %+v", code, r)
	}
}
