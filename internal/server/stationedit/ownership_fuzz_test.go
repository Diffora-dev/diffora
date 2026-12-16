package stationedit_test

// The property this file checks, for every station file and edit the fuzzer
// builds: an edit the page saves changes the station of exactly the files the
// author chose, and every other file keeps the station it had.
//
// "Saves" means what internal/server/stationsave.go does: stationedit.Apply, then
// stations.Check on the result with the repo's files, and the file is written
// only when Check finds no error. "The station a file has" is what the map
// shows for it: match.Match, the same function `diffora match` and the page use,
// so the oracle never reads the text the way stationedit does.
//
// Run: go test ./internal/server/stationedit -run '^$' -fuzz FuzzSavedEditKeepsOwnership -fuzztime 60s
// The seeds below also run as a plain test in `go test ./...`.

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
	"github.com/Diffora-dev/diffora/internal/server/stationedit"
	"github.com/Diffora-dev/diffora/internal/stationfile/glob"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// The repo every generated station file is checked against.
var universe = []string{
	"src/checkout/a.py", "src/checkout/sub/b.py", "src/checkout/a_test.py",
	"src/payments/c.py", "src/payments/d.py", "src/pay.py",
	"src/refunds/e.py", "scripts/f.sh", "docs/x.md", "README.md",
}

// Globs a station can own, and paths or patterns the page can claim.
var ownPool = []string{
	"src/checkout/**", "src/payments/**", "scripts/**", "src/refunds/e.py", "README.md", "src/pay.py",
	"src/checkout/*", "src/payments/c.py", "src/payments/d.py", "src/*.py", "src/checkout/sub/b.py", "src/checkout/a.py",
}
var claimPool = append(slices.Clone(universe), "src/refunds/**", "scripts/*", "src/**", "src/checkout/sub/**", "*.md")

var ids = []string{"checkout", "payments", "refunds", "tools"}

// Words for names, zones and labels, including the characters that break a
// hand-written YAML editor: quotes, commas, brackets, braces, colons, hashes.
var words = []string{
	"Cart", "Payments, Inc", `takes "card"`, "a]b", "x}y", "k: v", "# not a comment",
	`files: ["src/pay.py"]`, "id: payments", `back\slash`, "Shop", "",
}

// bytes hands out the fuzzer's input as small choices; when it runs out every
// choice is 0, so any input builds a valid case.
type bytes struct{ b []byte }

func (r *bytes) n(k int) int {
	if len(r.b) == 0 || k <= 1 {
		return 0
	}
	v := int(r.b[0])
	r.b = r.b[1:]
	return v % k
}
func (r *bytes) pick(s []string) string { return s[r.n(len(s))] }

// stationFile writes a station file in one of the shapes authors use: quoted or
// bare list items, padded columns, spaces inside brackets, trailing comments,
// files before or after group, and an outside station.
func stationFile(r *bytes) string {
	var b strings.Builder
	b.WriteString("stations:\n")
	if r.n(2) == 0 {
		b.WriteString("  # the shop\n")
	}
	k := 2 + r.n(3)
	left := slices.Clone(ownPool) // a glob goes to one station at most
	for i := 0; i < k; i++ {
		var globs []string
		for j := 0; j < 1+r.n(3) && len(left) > 0; j++ {
			at := r.n(len(left))
			g := left[at]
			left = slices.Delete(left, at, at+1)
			switch r.n(4) {
			case 0, 1:
				g = `"` + g + `"`
			case 2:
				if !strings.ContainsAny(g, "*") {
					break // a bare item; YAML needs quotes only around a leading *
				}
				g = `"` + g + `"`
			case 3:
				g = `"` + g + `"`
			}
			globs = append(globs, g)
		}
		sep := []string{", ", ",", " , "}[r.n(3)]
		list := "[" + strings.Join(globs, sep) + "]"
		if r.n(3) == 0 {
			list = "[ " + strings.Join(globs, sep) + " ]"
		}
		pad := strings.Repeat(" ", r.n(4))
		name := []string{ids[i], `"` + strings.ToUpper(ids[i][:1]) + ids[i][1:] + `, Inc"`}[r.n(2)]
		group := []string{"Shop", "Back office", `"Shop"`}[r.n(3)]
		var line string
		switch r.n(4) {
		case 0:
			line = fmt.Sprintf("  - {id: %s,%s name: %s, files: %s, group: %s}", ids[i], pad, name, list, group)
		case 1:
			line = fmt.Sprintf("  - id: %s\n    name: %s%s\n    files: %s\n    group: %s", ids[i], name, pad, list, group)
		case 2:
			line = fmt.Sprintf("  - id: %s\n    name: %s\n    group: %s%s\n    files: %s", ids[i], name, group, pad, list)
		default:
			line = fmt.Sprintf("  - {id: %s,%s name: %s, group: %s,%s files: %s}", ids[i], pad, name, group, pad, list)
		}
		if r.n(3) == 0 {
			line += `   # owns ` + strings.Trim(globs[0], `"`) + `, see files: ["x"]`
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("  - {id: stripe, name: Stripe, group: External}   # no files: outside the repo\n\nedges:\n")
	b.WriteString("  - {from: " + ids[0] + ", to: " + ids[1] + ", label: charges card}\n")
	b.WriteString("  - {from: " + ids[1] + ", to: stripe}\n")
	if r.n(2) == 0 {
		b.WriteString("\nhide: [\"docs/**\"]\n")
	}
	return b.String()
}

// ops builds one to three edits of any kind the page can send.
func ops(r *bytes) stationedit.Ops {
	var o stationedit.Ops
	targets := append(slices.Clone(ids), "stripe", "nosuch")
	for i := 0; i < 1+r.n(3); i++ {
		switch r.n(8) {
		case 0, 1:
			o.Move = append(o.Move, stationedit.Move{Path: r.pick(universe), To: r.pick(targets)})
		case 2, 3:
			paths := []string{r.pick(claimPool)}
			if r.n(2) == 0 {
				paths = append(paths, r.pick(claimPool))
			}
			o.Claim = append(o.Claim, stationedit.Claim{Paths: paths, To: r.pick(targets)})
		case 4:
			o.Rename = append(o.Rename, stationedit.Rename{ID: r.pick(targets), Name: r.pick(words)})
		case 5:
			o.Regroup = append(o.Regroup, stationedit.Regroup{ID: r.pick(targets), Group: r.pick(words)})
		case 6:
			o.AddEdge = append(o.AddEdge, stationedit.Edge{From: r.pick(targets), To: r.pick(targets), Label: r.pick(words)})
		case 7:
			if r.n(2) == 0 {
				o.Relabel = append(o.Relabel, stationedit.Edge{From: ids[0], To: ids[1], Label: r.pick(words)})
			} else {
				o.RemoveEdge = append(o.RemoveEdge, stationedit.Edge{From: ids[1], To: "stripe"})
			}
		}
	}
	return o
}

// placement is where the map puts each file: a station id, "unowned",
// "ambiguous" or "hidden".
func placement(t *testing.T, text string) map[string]string {
	res := stations.Check(text, universe)
	changes := make([]repo.Change, len(universe))
	for i, f := range universe {
		changes[i] = repo.Change{Path: f, Status: "M"}
	}
	rep, err := match.Match(res, changes)
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	at := map[string]string{}
	for _, f := range universe {
		at[f] = "hidden"
	}
	for _, s := range rep.Stations {
		for _, c := range s.Changes {
			at[c.Path] = s.ID
		}
	}
	for _, c := range rep.Unowned {
		at[c.Path] = "unowned"
	}
	for _, a := range rep.Ambiguous {
		at[a.Change.Path] = "ambiguous"
	}
	return at
}

func errors(text string) []string {
	var out []string
	for _, p := range stations.Check(text, universe).Problems {
		if p.Level == stations.Error {
			out = append(out, p.Code+": "+p.Msg)
		}
	}
	return out
}

// expected is the placement the author asked for: each moved file on its new
// station, each claimed file that no station owned on the claiming station, and
// every other file where it was. Apply runs every Move before every Claim.
func expected(before map[string]string, o stationedit.Ops) map[string]string {
	want := map[string]string{}
	for f, s := range before {
		want[f] = s
	}
	for _, m := range o.Move {
		if want[m.Path] != "hidden" {
			want[m.Path] = m.To
		}
	}
	for _, c := range o.Claim {
		for _, p := range c.Paths {
			g, err := glob.Compile(p)
			for _, f := range universe {
				if (f == p || (err == nil && g.Match(f))) && want[f] == "unowned" {
					want[f] = c.To
				}
			}
		}
	}
	return want
}

func FuzzSavedEditKeepsOwnership(f *testing.F) {
	for _, seed := range [][]byte{
		{}, {1, 2, 3, 4, 5, 6, 7, 8}, {0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 1, 5},
		[]byte("move src/pay.py to payments"), []byte("claim src/refunds/** for refunds"),
		{3, 1, 0, 3, 0, 1, 2, 0, 2, 3, 1, 1, 0, 2, 1, 0, 0, 0, 1, 1, 0, 0, 9, 3, 7, 0},
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		r := &bytes{in}
		old := stationFile(r)
		if es := errors(old); len(es) > 0 {
			t.Skipf("the generated file is not valid to begin with: %v", es)
		}
		o := ops(r)
		text, err := stationedit.Apply(old, o)
		if err != nil {
			return // refused: nothing is written
		}
		if len(errors(text)) > 0 {
			return // the save path refuses an invalid result: nothing is written
		}
		before, after, want := placement(t, old), placement(t, text), expected(placement(t, old), o)
		for _, file := range universe {
			if after[file] != want[file] {
				t.Errorf("%s: was on %s, the edit asked for %s, the saved file puts it on %s\nedit: %+v\n--- before\n%s--- after\n%s",
					file, before[file], want[file], after[file], o, old, text)
			}
		}
	})
}
