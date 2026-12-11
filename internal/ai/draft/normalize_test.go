package draft

import (
	"context"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

func TestNormalizeQuotesCommasAndColons(t *testing.T) {
	in := `stations:
  - {id: a, name: A, files: ["a/**"]}
  - {id: b, name: "B, Inc"}
edges:
  - {from: a, to: b, label: browses, publishes libraries}   # a/x.ts, line 3
  - {from: b, to: a, label: reads: config, prov: asserted}
hide: [".diffora/**", "b/**"]
`
	got := Normalize(in)
	for _, want := range []string{
		`label: "browses, publishes libraries"}   # a/x.ts, line 3`,
		`label: "reads: config", prov: asserted}`,
		`name: "B, Inc"}`,
		`files: ["a/**"]}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	res := stations.Check(got, []string{"a/x.ts", "b/y.ts"})
	if res.Errors() != 0 {
		t.Errorf("normalized file should parse: %+v", res.Problems)
	}
	if res0 := stations.Check(in, []string{"a/x.ts", "b/y.ts"}); res0.Errors() == 0 {
		t.Errorf("the unquoted input was expected to fail, so this test checks nothing")
	}
}

func TestNormalizeLeavesCleanFileAlone(t *testing.T) {
	if got := Normalize(goodYAML); got != goodYAML {
		t.Errorf("a clean file changed:\n%s", got)
	}
}

func TestRunFixesBadLabelWithoutRepair(t *testing.T) {
	bad := strings.Replace(goodYAML, "label: creates charge", "label: creates, charges", 1)
	bad = strings.Replace(bad, `[".diffora/**"]`, `[".diffora/**", "README.md"]`, 1)
	f := &fake{replies: []string{fenced(bad)}}
	out, err := Run(context.Background(), f, ".", repoFiles, 2, nil, nil) //nolint
	if err != nil {
		t.Fatal(err)
	}
	if out.Rounds != 0 || len(f.prompts) != 1 || out.Result.Errors() != 0 {
		t.Errorf("rounds=%d prompts=%d errors=%d", out.Rounds, len(f.prompts), out.Result.Errors())
	}
	if !strings.Contains(out.YAML, `"creates, charges"`) {
		t.Errorf("label not quoted:\n%s", out.YAML)
	}
}

func TestNormalizeShortensTooLongNamesAndLabels(t *testing.T) {
	in := `stations:
  - {id: fb, name: "Firebase (Firestore, Storage)", group: External, packages: ["firebase"]}
  - {id: a, name: A, files: ["a/**"]}
edges:
  - {from: a, to: fb, label: "fractional index, laser pointer"}   # a/x.ts
hide: [".diffora/**"]
`
	got := Normalize(in)
	for _, want := range []string{`name: Firebase,`, `label: "fractional index, laser"}`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if r := stations.Check(got, []string{"a/x.ts"}); r.Errors() != 0 {
		t.Errorf("should check clean: %+v", r.Problems)
	}
	if r := stations.Check(in, []string{"a/x.ts"}); r.Errors() == 0 {
		t.Errorf("the input was expected to break the limits")
	}
}
