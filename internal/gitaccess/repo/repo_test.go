package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiffLinesAndReadFiles(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "a.ts", "1\n2\n3\n4\n5\n6\n")
	write(t, dir, "with space/b.ts", "x\ny\n")
	write(t, dir, "gone.ts", "z\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "checkout", "-q", "-b", "pr")
	write(t, dir, "a.ts", "1\n2 changed\n3\n5\n6\n7\n8\n") // line 2 changed, line 4 deleted, 7-8 added
	write(t, dir, "with space/b.ts", "x\ny\nz\n")
	write(t, dir, "new.ts", "n1\nn2\n")
	os.Remove(filepath.Join(dir, "gone.ts"))
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "pr")

	got, err := DiffLines(dir, "main", "pr")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]Range{
		"a.ts":            {{2, 2}, {3, 3}, {6, 7}},
		"with space/b.ts": {{3, 3}},
		"new.ts":          {{1, 2}},
	}
	if !reflect.DeepEqual(got["with space/b.ts"], want["with space/b.ts"]) || !reflect.DeepEqual(got["new.ts"], want["new.ts"]) {
		t.Errorf("got %v", got)
	}
	if _, ok := got["gone.ts"]; ok {
		t.Error("a deleted file has no new-side lines")
	}
	// a.ts: the exact hunks depend on git's diff; check that every changed line is covered.
	cover := func(l int) bool {
		for _, r := range got["a.ts"] {
			if l >= r.Start && l <= r.End {
				return true
			}
		}
		return false
	}
	for _, l := range []int{2, 3, 6, 7} {
		if !cover(l) {
			t.Errorf("line %d of a.ts not covered: %v", l, got["a.ts"])
		}
	}

	blobs, err := ReadFiles(dir, "main", []string{"a.ts", "aa\nmain:gone.ts", "with space/b.ts", "missing.ts", "gone.ts"})
	if err != nil {
		t.Fatal(err)
	}
	if string(blobs["a.ts"]) != "1\n2\n3\n4\n5\n6\n" || string(blobs["with space/b.ts"]) != "x\ny\n" || string(blobs["gone.ts"]) != "z\n" {
		t.Errorf("blobs = %q", blobs)
	}
	if _, ok := blobs["missing.ts"]; ok {
		t.Error("missing file should be left out")
	}
}

func TestDiffText(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "a.ts", "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n")
	write(t, dir, "gone.ts", "z\n")
	write(t, dir, "img.bin", "a\x00b")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "checkout", "-q", "-b", "pr")
	write(t, dir, "a.ts", "1\n2 changed\n3\n4\n5\n6\n7\n8\n9\n10\n11\n")
	write(t, dir, "new.ts", "n1\n--- looks like a header\n")
	write(t, dir, "img.bin", "a\x00c")
	os.Remove(filepath.Join(dir, "gone.ts"))
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "pr")

	got, err := DiffText(dir, "main", "pr")
	if err != nil {
		t.Fatal(err)
	}
	a := got["a.ts"]
	if a.Add != 2 || a.Del != 1 || len(a.Hunks) != 2 {
		t.Fatalf("a.ts: %+v", a)
	}
	first := a.Hunks[0].Lines
	// line 2 is replaced; the lines around it are context with both line numbers
	if first[0] != (DiffLine{K: "ctx", S: "1", Old: 1, New: 1}) || first[1] != (DiffLine{K: "del", S: "2", Old: 2}) || first[2] != (DiffLine{K: "add", S: "2 changed", New: 2}) {
		t.Errorf("hunk: %+v", first)
	}
	n := got["new.ts"]
	if n.Add != 2 || n.Del != 0 || n.Hunks[0].Lines[1].S != "--- looks like a header" {
		t.Errorf("new.ts: %+v", n)
	}
	g := got["gone.ts"]
	if g.Del != 1 || g.Add != 0 {
		t.Errorf("gone.ts: %+v", g)
	}
	if !got["img.bin"].Binary {
		t.Errorf("img.bin: %+v", got["img.bin"])
	}
}

func TestDiffTextTruncates(t *testing.T) {
	var b strings.Builder
	for i := 0; i < MaxDiffLines+50; i++ {
		b.WriteString("+x\n")
	}
	text := "diff --git a/big.ts b/big.ts\nnew file mode 100644\n--- /dev/null\n+++ b/big.ts\n@@ -0,0 +1," + strconv.Itoa(MaxDiffLines+50) + " @@\n" + b.String()
	f := parseDiff(text)["big.ts"]
	if !f.Truncated || len(f.Hunks[0].Lines) != MaxDiffLines || f.Add != MaxDiffLines+50 {
		t.Errorf("truncated=%v kept=%d add=%d", f.Truncated, len(f.Hunks[0].Lines), f.Add)
	}
}

func TestLineCounts(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "a.ts", "1\n2\n3\n")
	write(t, dir, "with space/b: c.ts", "x\ny\n")
	write(t, dir, "empty.ts", "")
	write(t, dir, "bin.dat", "a\x00b\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	got, err := LineCounts(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"a.ts": 3, "with space/b: c.ts": 2}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func nonASCIIRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "core.quotepath", "true")
	write(t, dir, "é.go", "1\n2\n3\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	return dir
}

func TestLineCountsNonASCII(t *testing.T) {
	got, err := LineCounts(nonASCIIRepo(t), "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"é.go": 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestGitDoesNotQuotePaths(t *testing.T) {
	out, err := Git(nonASCIIRepo(t), "ls-files")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "é.go" {
		t.Fatalf("got %q want %q", got, "é.go")
	}
}

func prRepo(t *testing.T, paths ...string) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	for _, p := range paths {
		write(t, dir, p, "1\n2\n3\n")
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "checkout", "-q", "-b", "pr")
	for _, p := range paths {
		write(t, dir, p, "1\n2 changed\n3\n")
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "pr")
	return dir
}

func TestDiffTextIgnoresExternalDiff(t *testing.T) {
	dir := prRepo(t, "a.ts")
	git(t, dir, "config", "diff.external", "true")
	got, err := DiffText(dir, "main", "pr")
	if err != nil {
		t.Fatal(err)
	}
	if a := got["a.ts"]; a.Add != 1 || a.Del != 1 || len(a.Hunks) != 1 {
		t.Fatalf("a.ts: %+v", a)
	}
}

func TestDiffLinesIgnoresExternalDiff(t *testing.T) {
	dir := prRepo(t, "a.ts")
	git(t, dir, "config", "diff.external", "true")
	got, err := DiffLines(dir, "main", "pr")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Range{{2, 2}}; !reflect.DeepEqual(got["a.ts"], want) {
		t.Fatalf("got %v", got)
	}
}

func TestDiffPathsIgnoreNoprefix(t *testing.T) {
	dir := prRepo(t, "b/x.ts", "a/y.ts")
	os.Remove(filepath.Join(dir, "a/y.ts"))
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "delete a/y.ts")
	git(t, dir, "config", "diff.noprefix", "true")
	text, err := DiffText(dir, "main", "pr")
	if err != nil {
		t.Fatal(err)
	}
	lines, err := DiffLines(dir, "main", "pr")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"b/x.ts", "a/y.ts"} {
		if _, ok := text[p]; !ok {
			t.Errorf("DiffText lost %q: %v", p, text)
		}
	}
	if _, ok := lines["b/x.ts"]; !ok {
		t.Errorf("DiffLines lost %q: %v", "b/x.ts", lines)
	}
}
