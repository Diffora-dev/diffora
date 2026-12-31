//go:build !notreesitter

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/codeanalysis/scan"
	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// A repo with a Python, a Java and a Go part, each calling into a library
// station. The real readers and the real resolvers run; nothing is stubbed.
func TestScanTracesCallsInPythonJavaAndGo(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module github.com/acme/mono\n\ngo 1.22\n",

		"py/lib/pkg/__init__.py": "from .core import run\n",
		"py/lib/pkg/core.py":     "def run():\n    return 1\n",
		"py/app/main.py":         "from pkg import run\n\ndef main():\n    run()\n",

		"java/lib/src/main/java/com/acme/lib/Util.java": "package com.acme.lib;\n\npublic class Util {\n    public static int helper() { return 1; }\n}\n",
		"java/app/src/main/java/com/acme/app/Main.java": "package com.acme.app;\n\nimport com.acme.lib.Util;\n\npublic class Main {\n    int run() { return Util.helper(); }\n}\n",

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
edges: []
`
	sres := stations.Check(stationFile, all)
	if sres.Errors() > 0 {
		t.Fatalf("station file: %+v", sres)
	}
	res := scan.Build(all, func(f string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, f)) }, sres, parsers.New())
	if res.Files != 8 || res.WithErrors != 0 {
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
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("cross-station calls:\n got:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if n := res.Imports["unresolved"]; n != 0 {
		t.Fatalf("%d imports did not resolve: %+v", n, res.Unresolved)
	}
}

func TestPRCheckOutsideImports(t *testing.T) {
	t.Run("PR check matches a Go import to its outside station", func(t *testing.T) {
		dir := t.TempDir()
		gitIn(t, dir, "init", "-q", "-b", "main")
		write(t, dir, "go.mod", "module example.com/shop\n")
		write(t, dir, ".diffora/stations.yaml", `stations:
  - {id: app, name: App, files: ["app/**", "go.mod"]}
  - {id: stripe, name: Stripe}
  - {id: github, name: GitHub}
edges:
  - {from: app, to: stripe}
  - {from: app, to: github}
hide: [".diffora/**"]
`)
		code := "package app\n\nimport \"github.com/stripe/stripe-go/v76/charge\"\n\nfunc Pay() {\n\tcharge.New(nil)\n}\n"
		write(t, dir, "app/pay.go", code)
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-q", "-m", "base")
		gitIn(t, dir, "checkout", "-q", "-b", "pr")
		write(t, dir, "app/pay.go", strings.Replace(code, "New(nil)", "Get(nil)", 1))
		gitIn(t, dir, "commit", "-q", "-a", "-m", "pr")

		var out, errw bytes.Buffer
		if code := run([]string{"match", "-C", dir, "-base", "main", "-json"}, &out, &errw); code != 0 {
			t.Fatalf("exit %d: %s", code, errw.String())
		}
		var rep struct {
			Edges []struct {
				From, To string
				Lit      bool
			}
		}
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("bad json: %v\n%s", err, out.String())
		}
		var lit []string
		for _, e := range rep.Edges {
			if e.Lit {
				lit = append(lit, e.From+">"+e.To)
			}
		}
		if got := strings.Join(lit, ","); got != "app>stripe" {
			t.Errorf("lit lines = %q, want app>stripe", got)
		}
	})
}

func TestScanTracesJavaScriptESModules(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "app/main.js", "import { render } from '../lib/view.jsx';\nrender();\n")
	write(t, dir, "lib/view.jsx", "import { label } from '../app/text.mjs';\nexport function render(){return <p>{label()}</p>}\n")
	write(t, dir, "app/text.mjs", "export function label(){return 'ok'}\n")
	write(t, dir, "app/main.test.js", "import { render } from '../lib/view.jsx';\nrender();\n")
	write(t, dir, ".diffora/stations.yaml", `stations:
  - {id: app, name: App, files: ["app/**"]}
  - {id: lib, name: Lib, files: ["lib/**"]}
edges: []
hide: [".diffora/**"]
`)
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "fixture")
	var out, errw bytes.Buffer
	if code := run([]string{"scan", "-C", dir, "-unresolved"}, &out, &errw); code != 0 {
		t.Fatalf("scan exit %d: %s", code, errw.String())
	}
	for _, want := range []string{"Read 4 source files", "0 unresolved", "app/main.js:2  render  ->  lib/view.jsx", "lib/view.jsx:2  label  ->  app/text.mjs"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "app/main.test.js:2") {
		t.Errorf("included a test call:\n%s", out.String())
	}
}
