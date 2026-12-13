// Package verify checks each line of the station file against what the code
// does, and lists the connections the code has that the file does not.
package verify

import (
	"sort"

	"github.com/Diffora-dev/diffora/internal/codeanalysis/scan"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// Status is how well the code backs one line of the station file.
type Status string

const (
	// Solid: code in one station uses something defined in the other, by a
	// call or by mentioning an imported name (a table, a constant, a type, a
	// function passed along).
	Solid Status = "solid"
	// Imported: code imports from the other station but never uses what it
	// imports. Dashed.
	Imported Status = "imported"
	// Declared: a package.json lists the dependency, but no import or call
	// exists. Dashed with a warning: it may be a leftover that needs cleanup.
	Declared Status = "declared"
	// Package: the other end is an outside service, and code in this station
	// imports that service's npm package. Drawn solid.
	Package Status = "package"
	// External: one end is an outside service with no files, and no import of
	// its package was found. Dashed: calls to a service can't be seen.
	External Status = "external"
	// Unproven: nothing in the code or the manifests backs the line. Dashed.
	Unproven Status = "unproven"
	// Reversed: the code uses it only in the opposite direction. Red.
	Reversed Status = "reversed"
	// Asserted: a person marked the line prov: asserted and the code does not
	// show it. Drawn dashed and never flagged as wrong.
	Asserted Status = "asserted"
)

// Edge is one line of the station file with the evidence found for it.
type Edge struct {
	From, To, Label string
	Line            int // line in the station file
	Status          Status
	Calls           []symbols.Site // calls from -> to
	Imports         []symbols.Site // imports from -> to, when there are no calls
	Manifests       []string       // package.json files that declare the dependency
	Reverse         []symbols.Site // calls to -> from, for Reversed
	Guessed         bool           // Package: matched by name, not by a packages list
	Prov            string         // the line's prov key in the station file, "" when absent
	NowProven       bool           // marked asserted, but the code backs it now
}

// Missing is a station pair the code connects that the file does not list.
type Missing struct {
	From, To string
	Calls    []symbols.Site
	Reverse  bool // the file lists the opposite direction
	Package  bool // an import of an outside service's package, not a use of repo code
}

// Report is the verdict on a whole station file.
type Report struct {
	Edges     []Edge
	Missing   []Missing
	Unclaimed []scan.PackageCount // outside packages no outside station claims
}

// Inputs is what the scan found, as verify needs it.
type Inputs struct {
	Uses      []symbols.Use
	Imports   []symbols.Use
	Declared  []scan.Declared
	Outside   []scan.OutsideUse
	Unclaimed []scan.PackageCount
}

// Count returns how many edges have status s.
func (r Report) Count(s Status) int {
	n := 0
	for _, e := range r.Edges {
		if e.Status == s {
			n++
		}
	}
	return n
}

type pair struct{ from, to string }

// Run classifies every edge in the result and finds the missing ones.
func Run(sr stations.Result, in Inputs) Report {
	uses, imports, declared := in.Uses, in.Imports, in.Declared
	calls := map[pair][]symbols.Site{}
	for _, u := range uses {
		calls[pair{u.From, u.To}] = u.Sites
	}
	imps := map[pair][]symbols.Site{}
	for _, u := range imports {
		imps[pair{u.From, u.To}] = u.Sites
	}
	decl := map[pair][]string{}
	for _, d := range declared {
		k := pair{d.From, d.To}
		seen := false
		for _, f := range decl[k] {
			if f == d.File {
				seen = true
			}
		}
		if !seen {
			decl[k] = append(decl[k], d.File)
		}
	}
	pkgs := map[pair]scan.OutsideUse{}
	for _, o := range in.Outside {
		pkgs[pair{o.From, o.To}] = o
	}
	outside := map[string]bool{}
	for _, s := range sr.Stations {
		if s.Outside {
			outside[s.ID] = true
		}
	}

	rep := Report{Unclaimed: in.Unclaimed}
	listed := map[pair]bool{}
	for _, e := range sr.Edges {
		k := pair{e.From, e.To}
		listed[k] = true
		re := Edge{From: e.From, To: e.To, Label: e.Label, Line: e.Line, Prov: e.Prov}
		switch {
		case len(calls[k]) > 0:
			re.Status, re.Calls = Solid, calls[k]
		case len(imps[k]) > 0:
			re.Status, re.Imports = Imported, imps[k]
		case len(pkgs[k].Sites) > 0:
			re.Status, re.Imports, re.Guessed = Package, pkgs[k].Sites, pkgs[k].Guessed
		case len(decl[k]) > 0:
			re.Status, re.Manifests = Declared, decl[k]
		case outside[e.From] || outside[e.To]:
			re.Status = External
		case len(calls[pair{e.To, e.From}]) > 0:
			re.Status, re.Reverse = Reversed, calls[pair{e.To, e.From}]
		default:
			re.Status = Unproven
		}
		if e.Prov == "asserted" {
			switch re.Status {
			case Solid, Package:
				re.NowProven = true // the claim is no longer needed
			default:
				re.Status = Asserted
			}
		}
		rep.Edges = append(rep.Edges, re)
	}
	var keys []pair
	for k := range calls {
		if !listed[k] {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(calls[keys[i]]) != len(calls[keys[j]]) {
			return len(calls[keys[i]]) > len(calls[keys[j]])
		}
		return keys[i].from+keys[i].to < keys[j].from+keys[j].to
	})
	for _, k := range keys {
		rep.Missing = append(rep.Missing, Missing{From: k.from, To: k.to, Calls: calls[k], Reverse: listed[pair{k.to, k.from}]})
	}
	for _, o := range in.Outside {
		k := pair{o.From, o.To}
		if !listed[k] {
			rep.Missing = append(rep.Missing, Missing{From: o.From, To: o.To, Calls: o.Sites, Package: true})
		}
	}
	return rep
}
