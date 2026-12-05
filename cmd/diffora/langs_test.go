//go:build !notreesitter

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/scan"
	"github.com/Diffora-dev/diffora/pkg/repo"
	"github.com/Diffora-dev/diffora/pkg/stations"
)

// A repo with a JavaScript, Python, Java and Go part, each calling into a library
// station. The real readers and the real resolvers run; nothing is stubbed.
func TestScanTracesCallsAcrossLanguages(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module github.com/acme/mono\n\ngo 1.22\n",

		"py/lib/pkg/__init__.py": "from .core import run\n",
		"py/lib/pkg/core.py":     "def run():\n    return 1\n",
		"py/app/main.py":         "from pkg import run\n\ndef main():\n    run()\n",

		"java/lib/src/main/java/com/acme/lib/Util.java": "package com.acme.lib;\n\npublic class Util {\n    public static int helper() { return 1; }\n}\n",
		"java/app/src/main/java/com/acme/app/Main.java": "package com.acme.app;\n\nimport com.acme.lib.Util;\n\npublic class Main {\n    int run() { return Util.helper(); }\n}\n",

		"web/lib/mail.js": "export function send(id) {\n  return id;\n}\n",
		"web/app/main.js": "import { send } from \"../lib/mail.js\";\n\nexport function order(id) {\n  return send(id);\n}\n",

		"golang/lib/util/util.go": "package util\n\nfunc Helper() int { return 1 }\n",
		"golang/lib/util/more.go": "package util\n\nfunc Other() int { return 2 }\n",
		"golang/app/main.go":      "package main\n\nimport \"github.com/acme/mono/golang/lib/util\"\n\nfunc main() { util.Other() }\n",
	}
	for p, body := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	all, err := repo.Files(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	const stationFile = `stations:
  - id: py-lib
    name: Python lib
    files: ["py/lib/**"]
  - id: py-app
    name: Python app
    files: ["py/app/**"]
  - id: java-lib
    name: Java lib
    files: ["java/lib/**"]
  - id: java-app
    name: Java app
    files: ["java/app/**"]
  - id: go-lib
    name: Go lib
    files: ["golang/lib/**"]
  - id: go-app
    name: Go app
    files: ["golang/app/**", "go.mod"]
  - id: web-lib
    name: Web lib
    files: ["web/lib/**"]
  - id: web-app
    name: Web app
    files: ["web/app/**"]
edges: []
`
	sres := stations.Check(stationFile, all)
	if sres.Errors() > 0 {
		t.Fatalf("station file: %+v", sres)
	}
	res, err := scan.Build(all, func(f string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, f)) }, sres, newParser())
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 10 || res.WithErrors != 0 {
		t.Fatalf("parsed %d files, %d with errors (%v)", res.Files, res.WithErrors, res.ErrorFiles)
	}
	var got []string
	for _, u := range res.Uses {
		for _, s := range u.Sites {
			got = append(got, u.From+"->"+u.To+" "+s.File+" "+s.Callee+" => "+s.To+" ("+s.Symbol+")")
		}
	}
	sort.Strings(got)
	want := []string{
		"go-app->go-lib golang/app/main.go util.Other => golang/lib/util/more.go (Other)",
		"java-app->java-lib java/app/src/main/java/com/acme/app/Main.java Util.helper => java/lib/src/main/java/com/acme/lib/Util.java (Util)",
		"py-app->py-lib py/app/main.py run => py/lib/pkg/core.py (run)",
		"web-app->web-lib web/app/main.js send => web/lib/mail.js (send)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("cross-station calls:\n got:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if n := res.Imports["unresolved"]; n != 0 {
		t.Fatalf("%d imports did not resolve: %+v", n, res.Unresolved)
	}
}
