package scan

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// fakeParser reads a tiny line format so the scan can be tested without tree-sitter:
//
//	import <module> <name>
//	def <name>
//	call <name>
//	export <name> <module>
type fakeParser struct{}

func (fakeParser) Handles(p string) bool { return strings.HasSuffix(p, ".ts") }

func (fakeParser) Parse(path string, src []byte) (lang.File, error) {
	f := lang.File{Path: path}
	for i, line := range strings.Split(string(src), "\n") {
		w := strings.Fields(line)
		if len(w) < 2 {
			continue
		}
		switch w[0] {
		case "import":
			f.Imports = append(f.Imports, lang.Import{Module: w[1], Specs: []lang.Spec{{Imported: w[2], Local: w[2]}}, Line: i + 1})
		case "def":
			f.Defs = append(f.Defs, lang.Def{Name: w[1], Kind: "function", StartLine: i + 1, EndLine: i + 3})
		case "call":
			f.Calls = append(f.Calls, lang.Call{Callee: w[1], Name: w[1], Root: w[1], Line: i + 1})
		case "export":
			f.Exports = append(f.Exports, lang.Export{Name: w[1], Original: w[1], Module: w[2]})
		}
	}
	return f, nil
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestRunFindsCrossStationCalls(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, ".diffora/stations.yaml", `stations:
  - {id: app,  name: App,  files: ["apps/app/**"]}
  - {id: mail, name: Mail, files: ["packages/mail/**"]}
edges:
  - {from: app, to: mail, label: sends}
`)
	write(t, dir, "packages/mail/package.json", `{"name":"@x/mail","main":"./src/index.ts"}`)
	write(t, dir, "packages/mail/src/index.ts", "export send ./send\n")
	write(t, dir, "packages/mail/src/send.ts", "def send\n")
	write(t, dir, "apps/app/route.ts", "import @x/mail send\ncall send\nimport react useState\nimport ./gone thing\n")
	write(t, dir, "apps/app/route.test.ts", "import @x/mail send\ncall send\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "x")

	r, err := Run(dir, ".diffora/stations.yaml", fakeParser{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Files != 4 {
		t.Errorf("files = %d", r.Files)
	}
	if len(r.Uses) != 1 || r.Uses[0].From != "app" || r.Uses[0].To != "mail" || len(r.Uses[0].Sites) != 1 {
		t.Fatalf("uses: %+v", r.Uses)
	}
	s := r.Uses[0].Sites[0]
	if s.File != "apps/app/route.ts" || s.To != "packages/mail/src/send.ts" || s.Line != 2 {
		t.Errorf("site: %+v", s)
	}
	if r.Imports["external"] != 1 || r.Imports["unresolved"] != 1 || len(r.Unresolved) != 1 || r.Unresolved[0].Module != "./gone" {
		t.Errorf("imports: %v %+v", r.Imports, r.Unresolved)
	}
}

func TestRunReportsStationFileErrors(t *testing.T) {
	for _, tc := range []struct {
		name, source, prefix, detail string
	}{
		{
			name:   "bad glob",
			source: "stations:\n  - id: app\n    name: App\n    files:\n      - \"a.ts\"\n      - \"/src/**\"\nedges: []\n",
			prefix: ".diffora/stations.yaml:6: bad-glob:",
			detail: "files: \"/src/**\"",
		},
		{
			name:   "multiple errors",
			source: "stations:\n  - {id: app, name: App, files: [\"a.ts\"]}\nedges: []\ntests: [\"/src/**\"]\nnot_tests: [\"/lib/**\"]\n",
			prefix: ".diffora/stations.yaml:4: bad-glob:",
			detail: "1 more error",
		},
		{
			name:   "error without line",
			source: "stations:\n  - {id: app, name: App, files: [\"a.ts\"]}\n  - {id: other, name: Other, files: [\"a.ts\"]}\nedges: []\n",
			prefix: ".diffora/stations.yaml: double-claimed-file:",
			detail: "a.ts is claimed",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			git(t, dir, "init", "-q", "-b", "main")
			write(t, dir, ".diffora/stations.yaml", tc.source)
			write(t, dir, "a.ts", "def x\n")
			git(t, dir, "add", "-A")
			git(t, dir, "commit", "-q", "-m", "x")
			_, err := Run(dir, ".diffora/stations.yaml", fakeParser{})
			if err == nil {
				t.Fatal("expected a station file error")
			}
			if msg := err.Error(); !strings.HasPrefix(msg, tc.prefix) || !strings.Contains(msg, tc.detail) || !strings.Contains(msg, "diffora check") {
				t.Errorf("error = %q, want prefix %q and details %q and check hint", msg, tc.prefix, tc.detail)
			}
		})
	}
}

func TestBuildGivesNoStationToDisputedFile(t *testing.T) {
	sres := stations.Check(`stations:
  - {id: a, name: A, files: ["src/**", "gen/**"]}
  - {id: b, name: B, files: ["src/old/**"]}
edges: []
hide: ["gen/**"]
`, nil)
	files := []string{"src/a.ts", "src/old/x.ts", "gen/y.ts"}
	r := Build(files, func(string) ([]byte, error) { return []byte("def f\n"), nil }, sres, fakeParser{})
	for file, want := range map[string]string{"src/a.ts": "a", "src/old/x.ts": "", "gen/y.ts": ""} {
		if got := r.Index.Owner(file); got != want {
			t.Errorf("Owner(%s) = %q, want %q", file, got, want)
		}
	}
}
