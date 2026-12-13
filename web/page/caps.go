package page

import (
	"encoding/json"
	"net/http"
)

// CapabilitiesPath is where a page asks the server behind it what it can do.
const CapabilitiesPath = "/api/capabilities"

// Capabilities is what a server behind a map page can do. The page asks once
// (GET CapabilitiesPath) and turns features on from the answer; a saved page has
// no server and shows none of them. Extra carries features a server adds beyond
// these (a hosted server's comments or agent panel, say), so they can be turned on
// without changing the page's contract. The page's side is web/src/caps.ts.
type Capabilities struct {
	Edit     bool            `json:"edit"`            // the Edit button: the review and the diagram
	Assign   bool            `json:"assign"`          // give unowned files a station
	Undo     bool            `json:"undo"`            // put the station file back after a save
	Files    bool            `json:"files"`           // GET /api/file/...: any file of the PR's head
	Graph    bool            `json:"graph"`           // GET /api/graph/...: callers and callees of any file
	Comments bool            `json:"comments"`        // GET/POST /api/comments/...: read the PR's GitHub comments, write comments and reviews back
	Extra    map[string]bool `json:"extra,omitempty"` // features beyond these
}

// ServeCapabilities answers a page's GET CapabilitiesPath.
func ServeCapabilities(w http.ResponseWriter, c Capabilities) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(c)
}
