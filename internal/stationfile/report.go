// Package stationfile holds what the commands share about the station file:
// its default path and the printer for a check report.
package stationfile

import (
	"fmt"
	"io"

	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// DefaultFile is where the station file lives, relative to the repo root.
const DefaultFile = ".diffora/stations.yaml"

// perCodeLimit caps how many problems of one code are printed.
const perCodeLimit = 20

// Report prints the check result r for the station file name to w, at most
// perCodeLimit problems per code.
func Report(w io.Writer, name string, r stations.Result) {
	fmt.Fprintf(w, "%s: %d errors, %d warnings, %d TODO(confirm)\n", name, r.Errors(), r.Warnings(), r.TodoCount)
	shown := map[string]int{}
	hidden := map[string]int{}
	var order []string
	for _, p := range r.Problems {
		if shown[p.Code] == 0 && hidden[p.Code] == 0 {
			order = append(order, p.Code)
		}
		if shown[p.Code] >= perCodeLimit {
			hidden[p.Code]++
			continue
		}
		shown[p.Code]++
		loc := "       "
		if p.Line > 0 {
			loc = fmt.Sprintf("line %-3d", p.Line)
		}
		fmt.Fprintf(w, "%-7s %s %-20s %s\n", p.Level, loc, p.Code, p.Msg)
	}
	for _, code := range order {
		if n := hidden[code]; n > 0 {
			fmt.Fprintf(w, "        ...and %d more %s\n", n, code)
		}
	}
}
