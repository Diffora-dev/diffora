// Package home renders Diffora's home page: the box where you paste a GitHub
// pull request link, and the same page in its opening and could-not-open states.
package home

import (
	_ "embed"
	"html"
	"strings"
)

//go:embed home.html
var page string

// Modes the page can start in.
const (
	ModeHome     = "home"     // empty box, ready for a link
	ModeOpening  = "opening"  // a pull request is being prepared; the page polls Poll
	ModeNotFound = "notfound" // the pull request could not be found (or is not public)
	ModeFailed   = "failed"   // something else went wrong; Message says what
)

// State is what the server knows when it sends the page.
type State struct {
	Mode    string
	URL     string // the link to show in the box
	Poll    string // address that reports progress while opening
	Message string // plain text for failed
}

// Render fills the page. Every value goes in as escaped attribute text.
func Render(s State) []byte {
	if s.Mode == "" {
		s.Mode = ModeHome
	}
	r := strings.NewReplacer(
		"__MODE__", html.EscapeString(s.Mode),
		"__URL__", html.EscapeString(s.URL),
		"__POLL__", html.EscapeString(s.Poll),
		"__MESSAGE__", html.EscapeString(s.Message),
	)
	return []byte(r.Replace(page))
}
