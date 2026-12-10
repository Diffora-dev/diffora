package glob

import (
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{"src/payments/**", "src/payments/refund.py", true},
		{"src/payments/**", "src/payments/a/b/c.py", true},
		{"src/payments/**", "src/payments", false},
		{"src/payments/**", "src/paymentsx/a.py", false},
		{"src/payments/**", "src/emails/a.py", false},
		{"**", "any/thing.txt", true},
		{"**/*.md", "README.md", true},
		{"**/*.md", "docs/a/b.md", true},
		{"**/*.md", "docs/a/b.txt", false},
		{"src/*", "src/main.go", true},
		{"src/*", "src/sub/main.go", false},
		{"src/**/test", "src/test", true},
		{"src/**/test", "src/a/b/test", true},
		{"src/*.go", "src/a.go", true},
		{"src/*.go", "src/a.rs", false},
		{"a*b", "ab", true},
		{"a*b", "axxb", true},
		{"a*b", "axxbc", false},
		{"src/app/*", "src/app/main.kt", true},
		{"src/app/*", "src/app/search/x.kt", false},
		{"Src/**", "src/a", false},
		// [ ] are literal, so bracket folders (Next.js, SvelteKit) stay claimable.
		{"app/[id]/page.tsx", "app/[id]/page.tsx", true},
		{"app/[id]/**", "app/[id]/x/page.tsx", true},
		{"app/[id]/page.tsx", "app/i/page.tsx", false},
	}
	for _, c := range cases {
		p, err := Compile(c.pat)
		if err != nil {
			t.Fatalf("Compile(%q): %v", c.pat, err)
		}
		if got := p.Match(c.path); got != c.want {
			t.Errorf("%q vs %q: got %v, want %v", c.pat, c.path, got, c.want)
		}
	}
}

func TestCompileErrors(t *testing.T) {
	for _, bad := range []string{"", "/src/**", "src/", "src//a", "a**b", "src/**x"} {
		if _, err := Compile(bad); err == nil {
			t.Errorf("Compile(%q) should fail", bad)
		}
	}
}

func TestCompileRejectsUnmatchable(t *testing.T) {
	for bad, want := range map[string]string{
		"./src/**":     `"."`,
		"src/../x":     `".."`,
		"src/?.go":     `"?"`,
		"src/{a,b}.go": `"{"`,
	} {
		_, err := Compile(bad)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Compile(%q) = %v, want error naming %s", bad, err, want)
		}
	}
}
