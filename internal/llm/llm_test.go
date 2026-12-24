package llm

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
	"slices"
	"strings"
	"testing"
)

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

type apiCall struct {
	key, version string
	req          map[string]any
}

func fakeAPI(t *testing.T, reply string) (*httptest.Server, *apiCall) {
	t.Helper()
	got := &apiCall{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.key, got.version = r.Header.Get("x-api-key"), r.Header.Get("anthropic-version")
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got.req)
		_ = json.NewEncoder(w).Encode(map[string]any{"content": []map[string]string{{"type": "text", "text": reply}}})
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func (c *apiCall) content() string {
	return c.req["messages"].([]any)[0].(map[string]any)["content"].(string)
}

func TestAPIExploreSendsRepoContext(t *testing.T) {
	dir := newRepo(t)
	srv, got := fakeAPI(t, "REPLY")
	reply, err := API{Key: "sk-test", Model: "m-1", BaseURL: srv.URL}.Complete(context.Background(), Request{Prompt: "PROMPT", Dir: dir, Explore: true})
	if err != nil || reply != "REPLY" {
		t.Fatalf("reply %q, err %v", reply, err)
	}
	if got.key != "sk-test" || got.version != "2023-06-01" || got.req["model"] != "m-1" || got.req["max_tokens"] != float64(8192) {
		t.Errorf("key=%q version=%q req=%v", got.key, got.version, got.req)
	}
	if c := got.content(); !strings.HasPrefix(c, "PROMPT") || !strings.Contains(c, "src/payments/client.py") || !strings.Contains(c, "# Store") {
		t.Errorf("message should carry the prompt, tree and key files:\n%s", c)
	}
}

func TestAPIWithoutExploreSendsThePromptAlone(t *testing.T) {
	dir := newRepo(t)
	srv, got := fakeAPI(t, "REPLY")
	reply, err := API{Key: "sk-test", BaseURL: srv.URL}.Complete(context.Background(), Request{Prompt: "PROMPT", Dir: dir})
	if err != nil || reply != "REPLY" {
		t.Fatalf("reply %q, err %v", reply, err)
	}
	if c := got.content(); c != "PROMPT" || got.req["max_tokens"] != float64(4096) || got.req["model"] != DefaultModel {
		t.Errorf("want the prompt alone, 4096 tokens, the default model; got %q %v", c, got.req)
	}
}

func TestAPIBackendError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"invalid x-api-key"}}`)
	}))
	defer srv.Close()
	_, err := API{Key: "sk-secret", BaseURL: srv.URL}.Complete(context.Background(), Request{Prompt: "p"})
	if err == nil || !strings.Contains(err.Error(), "invalid x-api-key") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "sk-secret") {
		t.Error("the key must never appear in errors")
	}
}

func flagValue(args []string, flag string) (string, bool) {
	i := slices.Index(args, flag)
	if i < 0 || i+1 >= len(args) {
		return "", false
	}
	return args[i+1], true
}

func TestCLIExploreKeepsReadToolsInTheRepo(t *testing.T) {
	dir := newRepo(t)
	script := filepath.Join(t.TempDir(), "claude")
	argsFile := filepath.Join(t.TempDir(), "args")
	body := fmt.Sprintf("#!/bin/sh\npwd -P > %q\nfor a in \"$@\"; do printf '%%s\\n' \"$a\" >> %q; done\necho REPLY\n", argsFile, argsFile)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	reply, err := CLI{Bin: script}.Complete(context.Background(), Request{Prompt: "PROMPT", Dir: dir, Explore: true})
	if err != nil || reply != "REPLY\n" {
		t.Fatalf("reply %q, err %v", reply, err)
	}
	recorded, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(recorded), "\n"), "\n")
	cwd, args := lines[0], lines[1:]
	real, _ := filepath.EvalSymlinks(dir)
	if cwd != real {
		t.Errorf("should run inside the repo (%s), got %s", real, cwd)
	}
	if prompt, ok := flagValue(args, "-p"); !ok || prompt != "PROMPT" {
		t.Errorf("want -p PROMPT, got %q", args)
	}
	if tools, ok := flagValue(args, "--tools"); !ok || tools != "Read,Glob,Grep,Bash" {
		t.Errorf("want --tools Read,Glob,Grep,Bash, got %q (ok=%v)", tools, ok)
	}
	allowed, ok := flagValue(args, "--allowedTools")
	if !ok {
		t.Fatalf("missing --allowedTools in %q", args)
	}
	allowedList := strings.Split(allowed, ",")
	for _, want := range []string{"Read", "Glob", "Grep", "Bash(git ls-files:*)", "Bash(git log:*)", "Bash(git show:*)"} {
		if !slices.Contains(allowedList, want) {
			t.Errorf("--allowedTools missing %q: %s", want, allowed)
		}
	}
	if slices.Contains(allowedList, "Write") || slices.Contains(allowedList, "Edit") {
		t.Errorf("--allowedTools must be read-only: %s", allowed)
	}
	disallowed, ok := flagValue(args, "--disallowedTools")
	if !ok {
		t.Fatalf("missing --disallowedTools in %q", args)
	}
	disallowedList := strings.Split(disallowed, ",")
	for _, tool := range []string{"Write", "Edit", "NotebookEdit", "WebFetch", "WebSearch"} {
		if !slices.Contains(disallowedList, tool) {
			t.Errorf("--disallowedTools missing %q: %s", tool, disallowed)
		}
	}
}

func TestCLIWithoutExploreIsLockedDown(t *testing.T) {
	script := filepath.Join(t.TempDir(), "claude")
	out := filepath.Join(t.TempDir(), "args")
	entries := filepath.Join(t.TempDir(), "entries")
	body := fmt.Sprintf("#!/bin/sh\npwd -P > %q\nls -A > %q\nfor a in \"$@\"; do printf '%%s\\n' \"$a\" >> %q; done\necho reply\n", out, entries, out)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := newRepo(t)
	reply, err := CLI{Bin: script}.Complete(context.Background(), Request{Prompt: "PROMPT", Dir: dir})
	if err != nil || strings.TrimSpace(reply) != "reply" {
		t.Fatalf("reply = %q, err = %v", reply, err)
	}
	recorded, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(recorded), "\n"), "\n")
	cwd, args := lines[0], lines[1:]
	if tools, ok := flagValue(args, "--tools"); !ok || tools != "" {
		t.Errorf("want --tools with an empty value, got %q", args)
	}
	if !slices.Contains(args, "--strict-mcp-config") {
		t.Errorf("missing --strict-mcp-config in %q", args)
	}
	real, _ := filepath.EvalSymlinks(dir)
	if cwd == real {
		t.Errorf("ran inside the repo: %s", cwd)
	}
	if dirEntries, err := os.ReadFile(entries); err != nil || len(bytes.TrimSpace(dirEntries)) != 0 {
		t.Errorf("temp dir should be empty: entries=%q err=%v", dirEntries, err)
	}
	if _, err := os.Stat(cwd); !os.IsNotExist(err) {
		t.Errorf("temp dir %s should be removed after the call (stat err = %v)", cwd, err)
	}
}

func TestCLIWithoutExploreSendsPromptOnStdin(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "claude")
	body := "#!/bin/sh\nfor a in \"$@\"; do echo \"$a\" >> " + dir + "/args; done\ncat > " + dir + "/stdin\necho REPLY\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	prompt := "PROMPT " + strings.Repeat("x", 200_000)
	reply, err := CLI{Bin: script}.Complete(context.Background(), Request{Prompt: prompt})
	if err != nil || reply != "REPLY\n" {
		t.Fatalf("reply %q, err %v", reply, err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	stdin, _ := os.ReadFile(filepath.Join(dir, "stdin"))
	if strings.Contains(string(args), "PROMPT") {
		t.Errorf("prompt passed as an argument: %.80q", args)
	}
	if string(stdin) != prompt {
		t.Errorf("stdin is %d bytes, want the %d-byte prompt", len(stdin), len(prompt))
	}
}

func TestCLIBackendFailure(t *testing.T) {
	script := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho 'not logged in' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := CLI{Bin: script}.Complete(context.Background(), Request{Prompt: "p", Dir: t.TempDir(), Explore: true})
	if err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Errorf("err = %v", err)
	}
}

func TestCLIKeepsReplyWhenChildHoldsOutput(t *testing.T) {
	script := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho reply\nsleep 30 &\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	reply, err := CLI{Bin: script}.Complete(context.Background(), Request{Prompt: "p", Dir: t.TempDir(), Explore: true})
	if err != nil || reply != "reply\n" {
		t.Errorf("reply = %q, err = %v", reply, err)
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

func TestCodexArgs(t *testing.T) {
	got := strings.Join(Codex{Model: "m"}.Args("/r", "/o"), " ")
	for _, want := range []string{"exec", "-s read-only", "-C /r", "-o /o", "-m m"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}
