package symbols

import (
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

func TestStripJSONC(t *testing.T) {
	in := "{\n // Next comment\n \"a\": \"x // not a comment\", /* block */\n \"b\": [1, 2,],\n}\n"
	got := string(stripJSONC([]byte(in)))
	if strings.Contains(got, "Next comment") || strings.Contains(got, "block") || strings.Contains(got, ",]") || strings.Contains(got, ",\n}") {
		t.Errorf("not cleaned: %q", got)
	}
	if !strings.Contains(got, "x // not a comment") {
		t.Errorf("string content changed: %q", got)
	}
}

func TestAliasResolution(t *testing.T) {
	cfg := map[string]string{
		"tsconfig.base.json": `{"compilerOptions": {"paths": {"@lib/*": ["packages/lib/src/*"]}}}`,
		"apps/merchant/tsconfig.json": `{
  // Next.js app
  "extends": "../../tsconfig.base.json",
  "compilerOptions": {
    "baseUrl": ".",
    "paths": { "@/*": ["./*"], "@/special": ["./lib/special-entry.ts"] },
  },
}`,
		"apps/admin/tsconfig.json": `{"compilerOptions": {"paths": {"@/*": ["./src/*"]}}}`,
	}
	srcs := []string{
		"apps/merchant/app/page.tsx", "apps/merchant/lib/logger.ts", "apps/merchant/lib/special-entry.ts", "apps/merchant/lib/util/index.ts",
		"apps/admin/src/lib/x.ts", "apps/admin/app/page.tsx",
	}
	var files []lang.File
	var paths []string
	for _, p := range srcs {
		files = append(files, lang.File{Path: p})
		paths = append(paths, p)
	}
	for p := range cfg {
		paths = append(paths, p)
	}
	exists := func(p string) bool {
		if _, ok := cfg[p]; ok {
			return true
		}
		for _, s := range srcs {
			if s == p {
				return true
			}
		}
		return false
	}
	read := func(p string) ([]byte, error) { return []byte(cfg[p]), nil }
	ws := LoadWorkspace(paths, read, exists)
	ix := NewIndex(files, ws, func(string) string { return "" })

	cases := []struct {
		from, spec, want string
		kind             Kind
	}{
		{"apps/merchant/app/page.tsx", "@/lib/logger", "apps/merchant/lib/logger.ts", Internal},
		{"apps/merchant/app/page.tsx", "@/lib/util", "apps/merchant/lib/util/index.ts", Internal},
		{"apps/merchant/app/page.tsx", "@/special", "apps/merchant/lib/special-entry.ts", Internal},
		{"apps/merchant/app/page.tsx", "lib/logger", "apps/merchant/lib/logger.ts", Internal}, // bare, through baseUrl
		{"apps/admin/app/page.tsx", "@/lib/x", "apps/admin/src/lib/x.ts", Internal},
		{"apps/merchant/app/page.tsx", "@/lib/missing", "", Unresolved},
		{"apps/merchant/app/page.tsx", "react", "", External},
		{"apps/merchant/app/page.tsx", "@lib/thing", "", External}, // paths in the child replace the parent's, as in TypeScript
	}
	for _, c := range cases {
		got, kind := ix.ResolveModule(c.from, c.spec)
		if got != c.want || kind != c.kind {
			t.Errorf("%s %q: got (%q, %s), want (%q, %s)", c.from, c.spec, got, kind, c.want, c.kind)
		}
	}
}
