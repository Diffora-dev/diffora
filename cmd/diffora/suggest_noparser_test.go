//go:build notreesitter

package main

import (
	"bytes"
	"strings"
	"testing"
)

// With no parser, nothing about who calls can be confirmed, so only plain-word
// rules are suggested.
func TestSuggestWithoutAParser(t *testing.T) {
	dir := reviewRepo(t, map[string]string{
		".diffora/stations.yaml": "stations:\n  - {id: app, name: App, files: [\"src/**\"]}\nedges: []\nhide: [\".diffora/**\"]\n",
		"src/a.ts":               "export const a = 1;\n",
	})
	bin := scriptClaude(t, `cat >/dev/null
echo '{"rules":[{"station":"app","id":"a","callers":[],"evidence":[{"file":"src/a.ts"}]},{"station":"app","id":"b","must":"a stays one","evidence":[{"file":"src/a.ts"}]}]}'
`)
	var out, errw bytes.Buffer
	code := run([]string{"suggest", "-C", dir, "-backend", "claude", "-claude-bin", bin}, &out, &errw)
	if code != 0 || strings.Contains(out.String(), "callers:") || !strings.Contains(out.String(), "id: b,") ||
		!strings.Contains(out.String(), "has no parser") || !strings.Contains(errw.String(), "no parser") {
		t.Errorf("exit %d %s\n%s", code, errw.String(), out.String())
	}
}
