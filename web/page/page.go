// Package page renders the single-file HTML map from a match report.
package page

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

// template.html is a copy of web/dist/template.html (run `node build.mjs` in
// web/ to refresh both). It holds one placeholder, in the data tag.
//
//go:embed template.html
var template string

const placeholder = "__DIFFORA_DATA__"

// Render returns the finished page with the report embedded as JSON.
func Render(rep match.Report) ([]byte, error) {
	data, err := json.Marshal(rep)
	if err != nil {
		return nil, err
	}
	return []byte(fill(template, data)), nil
}

// fill puts data in place of the placeholder. "</" is written as "<\/" so a
// file name like "</script>" cannot end the data tag early (JSON reads "\/" as "/").
// Only the first placeholder is replaced, and the data is never searched again.
func fill(tpl string, data []byte) string {
	safe := strings.ReplaceAll(string(data), "</", `<\/`)
	return strings.Replace(tpl, placeholder, safe, 1)
}

// check is used by tests and by Render's callers that want to fail early.
func check() error {
	if n := strings.Count(template, placeholder); n != 1 {
		return fmt.Errorf("page template has %d data placeholders, want 1", n)
	}
	return nil
}
