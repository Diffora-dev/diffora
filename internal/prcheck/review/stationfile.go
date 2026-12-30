package review

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// stationFile asks about every change the PR itself makes to the station file,
// from fork to head, that could loosen a later review.
func (r *Result) stationFile(dir, fork, file string) {
	before, berr := repo.Show(dir, fork, file)
	after, aerr := repo.Show(dir, r.Head, file)
	if berr != nil && aerr != nil || berr == nil && aerr == nil && bytes.Equal(before, after) {
		return
	}
	// No coverage check: only what the file itself says is compared.
	old, now := stations.Check(string(before), nil), stations.Check(string(after), nil)
	whole := func(line int, proof string) { r.changed(file, "", "", line, proof) }
	switch {
	case berr != nil:
		whole(0, fmt.Sprintf("this PR adds the station file %s (before: none; after: %s)", file, summary(now)))
	case aerr != nil:
		whole(0, fmt.Sprintf("this PR deletes the station file %s (before: %s; after: none)", file, summary(old)))
	case now.Errors() > 0:
		p := now.FirstError()
		whole(p.Line, fmt.Sprintf("the PR's station file cannot be read: %s: %s", p.Code, p.Msg))
	case old.Errors() > 0:
		whole(0, "the station file had errors before this PR, so its changes to it cannot be compared")
	default:
		r.ownership(file, old, now)
		r.lists(file, old, now)
		r.rules(file, old, now)
	}
}

func summary(sres stations.Result) string {
	order, _ := rulesOf(sres)
	var names []string
	for _, k := range order {
		names = append(names, k.station+"/"+k.id)
	}
	return fmt.Sprintf("%d stations, rules %s", len(sres.Stations), text(set(names)))
}

func (r *Result) changed(file, station, rule string, line int, proof string) {
	r.Findings = append(r.Findings, Finding{ID: id(Ask, file, proof), Result: Ask, Rule: rule, Station: station, File: file, Line: line,
		Proof: proof, Clears: "Have a person approve this change to the station file, or undo it."})
}

// ownership asks about stations that are gone and about the files and, for an
// outside station, the packages that stand for each one. Names and groups
// change nothing the review reads.
func (r *Result) ownership(file string, old, now stations.Result) {
	is := map[string]stations.Station{}
	for _, s := range now.Stations {
		is[s.ID] = s
	}
	differ := func(station, what string, from, to []string, line int) {
		if a, b := set(from), set(to); !slices.Equal(a, b) {
			r.changed(file, station, "", line, fmt.Sprintf("station %s: %s changed from %s to %s", station, what, text(a), text(b)))
		}
	}
	was := map[string]bool{}
	for _, a := range old.Stations {
		was[a.ID] = true
		b, ok := is[a.ID]
		if !ok {
			r.changed(file, a.ID, "", 0, fmt.Sprintf("station %s was removed or its id changed (before: name %s, files %s; after: none)", a.ID, text(a.Name), text(set(a.Files))))
			continue
		}
		differ(a.ID, "files", a.Files, b.Files, b.Line)
		if a.Outside || b.Outside {
			differ(a.ID, "packages", a.Packages, b.Packages, b.Line)
		}
	}
	for _, b := range now.Stations {
		if !was[b.ID] && !b.Outside {
			r.changed(file, b.ID, "", b.Line, fmt.Sprintf("station %s is new and takes files: from none to %s", b.ID, text(set(b.Files))))
		}
	}
}

// lists asks about the lists that take files out of the review.
func (r *Result) lists(file string, old, now stations.Result) {
	for _, l := range []struct {
		name     string
		from, to []string
	}{{"hide", old.Hide, now.Hide}, {"tests", old.Tests, now.Tests}, {"not_tests", old.NotTests, now.NotTests}} {
		if a, b := set(l.from), set(l.to); !slices.Equal(a, b) {
			r.changed(file, "", "", 0, fmt.Sprintf("the %s list changed from %s to %s", l.name, text(a), text(b)))
		}
	}
}

type ruleAt struct{ station, id string }

func rulesOf(sres stations.Result) (order []ruleAt, byKey map[ruleAt]stations.Rule) {
	byKey = map[ruleAt]stations.Rule{}
	for _, s := range sres.Stations {
		for _, rule := range s.Rules {
			k := ruleAt{s.ID, rule.ID}
			order = append(order, k)
			byKey[k] = rule
		}
	}
	return order, byKey
}

func (r *Result) rules(file string, old, now stations.Result) {
	oldOrder, was := rulesOf(old)
	nowOrder, is := rulesOf(now)
	for _, k := range slices.Concat(oldOrder, nowOrder) {
		a, inOld := was[k]
		b, inNew := is[k]
		from, to, line := "none", "none", 0
		if inOld {
			from = ruleText(a)
		}
		if inNew {
			to, line = ruleText(b), b.Line
		}
		if from != to {
			r.changed(file, k.station, k.id, line, fmt.Sprintf("station %s: rule %s changed from %s to %s", k.station, k.id, from, to))
		}
		delete(was, k) // a rule on both sides is in both orders
		delete(is, k)
	}
}

// ruleText writes out every field of a rule but its id and line, so a field
// added to stations.Rule is compared without a change here.
func ruleText(rule stations.Rule) string {
	rule.Callers = set(rule.Callers)
	v := reflect.ValueOf(rule)
	var parts []string
	for i := range v.NumField() {
		name, val := strings.ToLower(v.Type().Field(i).Name), v.Field(i).Interface()
		if val == "" || name == "callers" && rule.Must != "" {
			continue // a field the rule's kind does not use
		}
		switch name {
		case "id", "line":
			continue
		case "block":
			name, val = "mode", "report"
			if rule.Block {
				val = "block"
			}
		}
		parts = append(parts, name+" "+text(val))
	}
	return strings.Join(parts, ", ")
}
