package draft

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/symbols"
	"github.com/Diffora-dev/diffora/internal/verify"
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

func TestTreeAndKeyFiles(t *testing.T) {
	files := []string{"README.md", "src/a/b/c/d/e.go", "src/a/b/c/f.go", "go.mod", "docs/x/README.md"}
	if got := Tree(files); !strings.Contains(got, "src/a/b/c/f.go") {
		t.Errorf("small repos list every file: %q", got)
	}
	big := make([]string, 0, 400)
	for i := 0; i < 400; i++ {
		big = append(big, fmt.Sprintf("src/a/b/c/d/f%d.go", i))
	}
	got := Tree(big)
	if !strings.Contains(got, "src/a/b/ (400 files)") || strings.Contains(got, "f1.go") {
		t.Errorf("big repos are summarised by folder: %q", got)
	}
	picked := PickKeyFiles(files)
	if len(picked) < 3 || picked[0] == "docs/x/README.md" && picked[1] == "README.md" {
		t.Errorf("shallow files first: %v", picked)
	}
}

func TestRepoContextSkipsBinary(t *testing.T) {
	dir := newRepo(t)
	ctx := RepoContext(dir, []string{"README.md", "build.gradle", "logo.png", "src/payments/client.py"})
	if !strings.Contains(ctx, "# Store") || !strings.Contains(ctx, "plugins {}") {
		t.Errorf("key files missing:\n%s", ctx)
	}
	if strings.Contains(ctx, "binary") {
		t.Errorf("binary file was included")
	}
}

type fake struct {
	replies []string
	prompts []string
}

func (f *fake) Name() string { return "fake" }
func (f *fake) Draft(_ context.Context, r Request) (string, error) {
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

func TestAPIBackend(t *testing.T) {
	dir := newRepo(t)
	var gotReq map[string]any
	var gotKey, gotVersion string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotVersion = r.Header.Get("x-api-key"), r.Header.Get("anthropic-version")
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		_ = json.NewEncoder(w).Encode(map[string]any{"content": []map[string]string{{"type": "text", "text": fenced(goodYAML)}}})
	}))
	defer srv.Close()

	b := API{Key: "sk-test", Model: "m-1", BaseURL: srv.URL}
	reply, err := b.Draft(context.Background(), Request{Prompt: "PROMPT", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "sk-test" || gotVersion != "2023-06-01" || gotReq["model"] != "m-1" {
		t.Errorf("key=%q version=%q req=%v", gotKey, gotVersion, gotReq)
	}
	msgs := gotReq["messages"].([]any)
	content := msgs[0].(map[string]any)["content"].(string)
	if !strings.HasPrefix(content, "PROMPT") || !strings.Contains(content, "src/payments/client.py") || !strings.Contains(content, "# Store") {
		t.Errorf("message should carry the prompt, tree and key files:\n%s", content)
	}
	if _, err := ExtractYAML(reply); err != nil {
		t.Error(err)
	}
}

func TestAPIBackendError(t *testing.T) {
	dir := newRepo(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"invalid x-api-key"}}`)
	}))
	defer srv.Close()
	_, err := API{Key: "sk-secret", BaseURL: srv.URL}.Draft(context.Background(), Request{Prompt: "p", Dir: dir})
	if err == nil || !strings.Contains(err.Error(), "invalid x-api-key") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "sk-secret") {
		t.Error("the key must never appear in errors")
	}
}

func TestCLIBackend(t *testing.T) {
	dir := newRepo(t)
	script := filepath.Join(t.TempDir(), "claude")
	argsFile := filepath.Join(t.TempDir(), "args")
	body := "#!/bin/sh\npwd -P > " + argsFile + "\nfor a in \"$@\"; do echo \"$a\" >> " + argsFile + "; done\ncat <<'EOF'\n" + fenced(goodYAML) + "EOF\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	reply, err := CLI{Bin: script}.Draft(context.Background(), Request{Prompt: "PROMPT", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractYAML(reply); err != nil {
		t.Error(err)
	}
	recorded, _ := os.ReadFile(argsFile)
	got := string(recorded)
	real, _ := filepath.EvalSymlinks(dir)
	if !strings.Contains(got, real) {
		t.Errorf("should run inside the repo (%s):\n%s", real, got)
	}
	for _, want := range []string{"-p", "PROMPT", "--allowedTools", "Read,Glob,Grep"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in args:\n%s", want, got)
		}
	}
	if strings.Contains(allowedTools, "Write") || strings.Contains(allowedTools, "Edit") {
		t.Error("the agent must be read-only")
	}
}

func TestCLIBackendFailure(t *testing.T) {
	script := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho 'not logged in' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := CLI{Bin: script}.Draft(context.Background(), Request{Prompt: "p", Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Errorf("err = %v", err)
	}
}

func TestLogRedactsSecretsAndNilIsSafe(t *testing.T) {
	var nilLog *Log
	nilLog.Printf("ignored %d", 1)
	nilLog.Block("t", "b")

	var buf bytes.Buffer
	lg := NewLog(&buf, "sk-secret-123", "")
	lg.Printf("key is sk-secret-123")
	lg.Block("hdr", "Authorization: sk-secret-123\n")
	got := buf.String()
	if strings.Contains(got, "sk-secret-123") || strings.Count(got, "[redacted]") != 2 {
		t.Errorf("not redacted:\n%s", got)
	}
}

type scripted struct {
	replies []string
	prompts []string
}

func (s *scripted) Name() string { return "scripted" }
func (s *scripted) Draft(_ context.Context, r Request) (string, error) {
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

func TestCodexArgs(t *testing.T) {
	got := strings.Join(Codex{Model: "m"}.Args("/r", "/o"), " ")
	for _, want := range []string{"exec", "-s read-only", "-C /r", "-o /o", "-m m"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}

type replyBackend struct{ replies []string }

func (r *replyBackend) Name() string { return "fake" }
func (r *replyBackend) Draft(context.Context, Request) (string, error) {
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

func TestOpenAIBackend(t *testing.T) {
	dir := newRepo(t)
	var gotReq map[string]any
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{
			{"message": map[string]string{"role": "assistant", "content": fenced(goodYAML)}},
		}})
	}))
	defer srv.Close()

	b := OpenAI{Key: "sk-test", Model: "gpt-x", BaseURL: srv.URL + "/v1/"}
	reply, err := b.Draft(context.Background(), Request{Prompt: "PROMPT", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer sk-test" || gotReq["model"] != "gpt-x" {
		t.Errorf("auth=%q req=%v", gotAuth, gotReq)
	}
	content := gotReq["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.HasPrefix(content, "PROMPT") || !strings.Contains(content, "src/payments/client.py") {
		t.Errorf("message should carry the prompt and the repo tree:\n%s", content)
	}
	if _, err := ExtractYAML(reply); err != nil {
		t.Error(err)
	}

	// Complete sends the prompt as it is, so the review route and PR chat work.
	var c Completer = b
	if _, err := c.Complete(context.Background(), "JUST THIS", nil); err != nil {
		t.Fatal(err)
	}
	if got := gotReq["messages"].([]any)[0].(map[string]any)["content"]; got != "JUST THIS" {
		t.Errorf("Complete changed the prompt: %v", got)
	}
	if c.ModelName() != "gpt-x" {
		t.Errorf("ModelName = %q", c.ModelName())
	}
}

func TestOpenAIBackendNoKeyForLocalServer(t *testing.T) {
	var hadAuth bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hadAuth = r.Header["Authorization"]
		fmt.Fprint(w, `{"choices":[{"message":{"content":"hello"}}]}`)
	}))
	defer srv.Close()
	got, err := OpenAI{Model: "local", BaseURL: srv.URL}.Complete(context.Background(), "p", nil)
	if err != nil || got != "hello" || hadAuth {
		t.Fatalf("got=%q err=%v authHeaderSent=%v", got, err, hadAuth)
	}
}

func TestOpenAIBackendErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"Incorrect API key provided"}}`)
	}))
	defer srv.Close()
	_, err := OpenAI{Key: "sk-secret", Model: "m", BaseURL: srv.URL}.Complete(context.Background(), "p", nil)
	if err == nil || !strings.Contains(err.Error(), "Incorrect API key provided") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "sk-secret") {
		t.Error("the key must never appear in errors")
	}
	if _, err := (OpenAI{Key: "k", BaseURL: srv.URL}).Complete(context.Background(), "p", nil); err == nil || !strings.Contains(err.Error(), "model") {
		t.Errorf("a missing model should be reported: %v", err)
	}
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[]}`)
	}))
	defer empty.Close()
	if _, err := (OpenAI{Model: "m", BaseURL: empty.URL}).Complete(context.Background(), "p", nil); err == nil {
		t.Error("a reply with no text should be an error")
	}
}

func TestOpenAIKeyIsRedactedInTheRunLog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"bad key sk-live-999"}}`)
	}))
	defer srv.Close()
	var buf bytes.Buffer
	lg := NewLog(&buf, "sk-live-999")
	_, _ = OpenAI{Key: "sk-live-999", Model: "m", BaseURL: srv.URL}.Complete(context.Background(), "p", lg)
	if strings.Contains(buf.String(), "sk-live-999") || !strings.Contains(buf.String(), "[redacted]") {
		t.Errorf("log should hide the key:\n%s", buf.String())
	}
}
