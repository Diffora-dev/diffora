package draft

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/codeanalysis/verify"
	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
)

const goodYAML = `stations:
  - {id: payments, name: Payments, files: ["src/payments/**"]}
  - {id: stripe,   name: Stripe}
edges:
  - {from: payments, to: stripe, label: creates charge}   # src/payments/client.py
hide: [".diffora/**"]
`

func fenced(y string) string { return "Here you go:\n```yaml\n" + y + "```\n" }

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range map[string]string{
		"README.md":              "# Store\n",
		"src/payments/client.py": "import stripe\n",
		"src/payments/refund.py": "x\n",
		"build.gradle":           "plugins {}\n",
		"logo.png":               "\x00\x01binary",
	} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func TestExtractYAML(t *testing.T) {
	cases := []struct {
		name, in string
		ok       bool
	}{
		{"fenced yaml", fenced(goodYAML), true},
		{"fence without language", "```\n" + goodYAML + "```", true},
		{"bare file", goodYAML, true},
		{"no yaml", "I could not read the repo.", false},
	}
	for _, c := range cases {
		got, err := ExtractYAML(c.in)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v", c.name, err)
			continue
		}
		if c.ok && !strings.HasPrefix(got, "stations:") {
			t.Errorf("%s: got %q", c.name, got)
		}
	}
}

type fake struct {
	replies []string
	prompts []string
}

func (f *fake) Name() string { return "fake" }
func (f *fake) Complete(_ context.Context, r llm.Request) (string, error) {
	f.prompts = append(f.prompts, r.Prompt)
	i := len(f.prompts) - 1
	if i >= len(f.replies) {
		i = len(f.replies) - 1
	}
	return f.replies[i], nil
}

var repoFiles = []string{"src/payments/client.py", "src/payments/refund.py", "README.md"}

func TestRunRepairs(t *testing.T) {
	bad := strings.Replace(goodYAML, "to: stripe", "to: strpe", 1)
	f := &fake{replies: []string{fenced(bad), fenced(goodYAML + "")}}
	// README.md is unowned in goodYAML, so hide it for the final draft.
	f.replies[1] = fenced(strings.Replace(goodYAML, `[".diffora/**"]`, `[".diffora/**", "README.md"]`, 1))
	out, err := Run(context.Background(), f, ".", repoFiles, 2, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Rounds != 1 || len(f.prompts) != 2 {
		t.Errorf("rounds=%d prompts=%d", out.Rounds, len(f.prompts))
	}
	if !strings.Contains(f.prompts[1], "unresolved-ref") || !strings.Contains(f.prompts[1], "README.md") {
		t.Errorf("repair prompt should list the problems:\n%s", f.prompts[1])
	}
	if out.Result.Errors() != 0 || len(repairIssues(out.Result)) != 0 {
		t.Errorf("final draft should be clean: %+v", out.Result.Problems)
	}
}

func TestRunGivesUpAfterMaxRepairs(t *testing.T) {
	bad := strings.Replace(goodYAML, "to: stripe", "to: strpe", 1)
	f := &fake{replies: []string{fenced(bad)}}
	out, err := Run(context.Background(), f, ".", repoFiles, 2, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.prompts) != 3 || out.Result.Errors() == 0 {
		t.Errorf("prompts=%d errors=%d", len(f.prompts), out.Result.Errors())
	}
}

func TestRunNoYAML(t *testing.T) {
	f := &fake{replies: []string{"sorry"}}
	if _, err := Run(context.Background(), f, ".", repoFiles, 1, nil, nil); err == nil {
		t.Error("want an error when the model never returns yaml")
	}
}

type scripted struct {
	replies []string
	prompts []string
}

func (s *scripted) Name() string { return "scripted" }
func (s *scripted) Complete(_ context.Context, r llm.Request) (string, error) {
	s.prompts = append(s.prompts, r.Prompt)
	if len(s.replies) == 0 {
		return "", fmt.Errorf("no reply")
	}
	out := s.replies[0]
	s.replies = s.replies[1:]
	return out, nil
}

func TestRefineAppliesBetterRevision(t *testing.T) {
	dir := newRepo(t)
	files := []string{"README.md", "src/payments/client.py", "src/payments/refund.py", "build.gradle", "logo.png"}
	first := Run2(t, files)
	rv := &scripted{replies: []string{"1. hide README.md, build.gradle, logo.png"}}
	b := &scripted{replies: []string{fenced(strings.Replace(goodYAML, `hide: [".diffora/**"]`, `hide: [".diffora/**", "README.md", "build.gradle", "logo.png"]`, 1))}}
	got := Refine(context.Background(), b, rv, dir, files, first, nil, nil, nil)
	if unowned(got.Result) != 0 || !strings.Contains(got.YAML, "logo.png") {
		t.Fatalf("revision not applied: %+v\n%s", got.Result.Problems, got.YAML)
	}
	if !strings.Contains(rv.prompts[0], "src/payments") && !strings.Contains(rv.prompts[0], "./ (") {
		t.Errorf("review prompt lacks the coverage report:\n%s", rv.prompts[0])
	}
}

func TestRefineKeepsDraftWhenNoChangesOrWorse(t *testing.T) {
	dir := newRepo(t)
	files := []string{"README.md", "src/payments/client.py", "src/payments/refund.py", "build.gradle", "logo.png"}
	first := Run2(t, files)
	if got := Refine(context.Background(), &scripted{}, &scripted{replies: []string{"NO CHANGES"}}, dir, files, first, nil, nil, nil); got.YAML != first.YAML {
		t.Error("NO CHANGES should keep the draft")
	}
	bad := "stations:\n  - {id: x, name: X, files: [\"nothing/**\"]}\nedges: []\nhide: []\n"
	if got := Refine(context.Background(), &scripted{replies: []string{fenced(bad)}}, &scripted{replies: []string{"1. change"}}, dir, files, first, nil, nil, nil); got.YAML != first.YAML {
		t.Error("a worse revision should be dropped")
	}
	if got := Refine(context.Background(), &scripted{}, &scripted{}, dir, files, first, nil, nil, nil); got.YAML != first.YAML {
		t.Error("a failed review should keep the draft")
	}
}

func Run2(t *testing.T, files []string) Outcome {
	t.Helper()
	o, err := Run(context.Background(), &scripted{replies: []string{fenced(goodYAML)}}, "", files, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestCoverageReportGroupsByFolder(t *testing.T) {
	o := Run2(t, []string{"src/payments/client.py", "docs/a.png", "docs/b.png", "app/x.go"})
	r := CoverageReport(o.Result)
	if !strings.Contains(r, "docs/ (2 files") || !strings.Contains(r, "looks like noise") || !strings.Contains(r, "app/ (1 files") {
		t.Errorf("report:\n%s", r)
	}
}

func TestEvidenceNamesStatusAndSites(t *testing.T) {
	rep := verify.Report{
		Edges: []verify.Edge{
			{From: "a", To: "b", Label: "calls", Status: verify.Reversed, Reverse: []symbols.Site{{File: "b/x.go", Line: 7}}},
			{From: "a", To: "c", Label: "uses", Status: verify.Unproven},
		},
		Missing: []verify.Missing{{From: "b", To: "c", Calls: []symbols.Site{{File: "b/y.go", Line: 3}}}},
	}
	got := Evidence(rep)
	for _, want := range []string{"a -> b", "reversed", "b/x.go:7", "a -> c", "unproven", "b -> c [b/y.go:3]"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

type replyBackend struct{ replies []string }

func (r *replyBackend) Name() string { return "fake" }
func (r *replyBackend) Complete(context.Context, llm.Request) (string, error) {
	x := r.replies[0]
	r.replies = r.replies[1:]
	return x, nil
}

func TestRepairFixesAStationFile(t *testing.T) {
	files := []string{"a.go"}
	bad := "stations:\n  - id: app\n    name: App\n    files: [\"a.go\"]\nedges:\n  - {from: app, to: ghost, label: x}\n"
	good := "stations:\n  - id: app\n    name: App\n    files: [\"a.go\"]\nedges: []\n"
	o, err := Repair(context.Background(), &replyBackend{[]string{"```yaml\n" + good + "```"}}, ".", bad, files, 2, nil, nil)
	if err != nil || o.Result.Errors() != 0 || o.YAML != good {
		t.Fatalf("err %v, errors %d, yaml %q", err, o.Result.Errors(), o.YAML)
	}
	// A reply that is no better is not kept.
	o, _ = Repair(context.Background(), &replyBackend{[]string{"no yaml here", "no yaml here"}}, ".", bad, files, 2, nil, nil)
	if o.Result.Errors() == 0 || o.YAML != bad {
		t.Errorf("kept a non-fix: %q", o.YAML)
	}
}
