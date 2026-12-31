package symbols

import (
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

func resolveIndex(assets []string, read func(string) ([]byte, error), parsed ...string) *Index {
	var files []lang.File
	for _, p := range parsed {
		files = append(files, lang.File{Path: p})
	}
	all := append(append([]string{}, parsed...), assets...)
	exists := func(p string) bool {
		for _, f := range all {
			if f == p {
				return true
			}
		}
		return false
	}
	ix := NewIndex(files, LoadWorkspace(all, read, exists), func(string) string { return "" })
	ix.SetFiles(all)
	return ix
}

func wantResolved(t *testing.T, ix *Index, want map[string]string) {
	t.Helper()
	for spec, file := range want {
		if got, kind := ix.ResolveModule("src/a.ts", spec); got != file || kind != Internal {
			t.Errorf("%s = %q %s, want %q", spec, got, kind, file)
		}
	}
}

func TestResolveUnparsedCandidates(t *testing.T) {
	assets := []string{
		"src/legacy.js", "src/types.d.ts", "src/comp/index.js",
		"src/w.d.ts", "src/w.js", "src/v.d.ts", "src/v.js",
		"src/u.d.ts", "src/styles.css", "src/styles.css.d.ts",
		"src/cli", "src/run", "src/theme.css",
		"src/o.mts", "src/q.mts", "src/q.js",
	}
	ix := resolveIndex(assets, nil, "src/a.ts", "src/w.ts", "src/u.tsx", "src/cli.ts", "src/theme.css.ts", "src/o/index.ts")
	wantResolved(t, ix, map[string]string{
		"./legacy":     "src/legacy.js",
		"./types":      "src/types.d.ts",
		"./comp":       "src/comp/index.js",
		"./w":          "src/w.ts",
		"./w.js":       "src/w.ts",
		"./u":          "src/u.tsx",
		"./v":          "src/v.d.ts",
		"./v.js":       "src/v.d.ts",
		"./styles.css": "src/styles.css",
		"./cli":        "src/cli.ts",
		"./run":        "src/run",
		"./theme.css":  "src/theme.css.ts",
		"./o":          "src/o/index.ts",
		"./q":          "src/q.js",
	})
}

func TestResolveExtraExtensions(t *testing.T) {
	assets := []string{
		"src/j.jsx", "src/m.mts", "src/n.mts", "src/ix/index.jsx", "src/id/index.d.ts", "tsconfig.json",
	}
	read := func(string) ([]byte, error) {
		return []byte(`{"compilerOptions": {"paths": {"@/*": ["./src/*"]}}}`), nil
	}
	ix := resolveIndex(assets, read, "src/a.ts")
	want := map[string]string{"./n.mjs": "src/n.mts", "@/n.mjs": "src/n.mts", "./j.js": "src/j.jsx", "@/j.js": "src/j.jsx"}
	for name, file := range map[string]string{
		"j": "src/j.jsx", "m": "src/m.mts", "ix": "src/ix/index.jsx", "id": "src/id/index.d.ts",
	} {
		want["./"+name], want["@/"+name] = file, file
	}
	wantResolved(t, ix, want)
}

func TestJavaScriptRelativeImports(t *testing.T) {
	ix := resolveIndex(nil, nil, "src/main.js", "src/lib.js", "src/lib.ts", "src/lib.jsx", "src/lib.mjs", "src/main.ts")
	for _, ext := range []string{".js", ".jsx", ".mjs"} {
		if f, k := ix.ResolveModule("src/main.js", "./lib"+ext); k != Internal || f != "src/lib"+ext {
			t.Errorf("%s resolved to %s (%s)", ext, f, k)
		}
	}
	if f, _ := ix.ResolveModule("src/main.ts", "./lib.js"); f != "src/lib.ts" {
		t.Errorf("TypeScript resolved to %s", f)
	}
	for _, p := range []string{"main.test.js", "main.spec.jsx", "__tests__/entry.mjs"} {
		if !IsTest(p) {
			t.Errorf("missed test %s", p)
		}
	}
}
