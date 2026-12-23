// Package page renders the single-file HTML map from a match report.
package page

import (
	_ "embed"
	"encoding/json"
	"errors"
	"regexp"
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

var dataTag = regexp.MustCompile(`(?s)<script id="diffora-data" type="application/json">(.*?)</script>`)

func Read(html []byte) (match.Report, error) {
	var rep match.Report
	m := dataTag.FindSubmatch(html)
	if m == nil {
		return rep, errors.New("the page has no data")
	}
	return rep, json.Unmarshal(m[1], &rep)
}
