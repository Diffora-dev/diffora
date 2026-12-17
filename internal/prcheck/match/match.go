// Package match places the files a PR changed onto the stations of the
// station file. It reads no code, only paths.
package match

import (
	"fmt"
	"sort"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/stationfile/glob"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// Station is one station and the changed files it owns.
type Station struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Group   string        `json:"group,omitempty"`
	Outside bool          `json:"outside"`
	Changes []repo.Change `json:"changes"`
	// Unchanged lists the station's other code files (test files left out), so the
	// page can open a station and show what its changed files sit next to.
	Unchanged []string `json:"unchanged,omitempty"`
}

// Why is one reason a line is lit: a changed definition, and the use at the
// other end that crosses to or from another station.
type Why struct {
	Kind      string `json:"kind"`                // caller, callee, package or import
	Def       string `json:"def,omitempty"`       // the changed definition
	File      string `json:"file"`                // file with the changed line
	Line      int    `json:"line"`                // first changed line in the definition
	Other     string `json:"other,omitempty"`     // file at the other end
	OtherLine int    `json:"otherLine,omitempty"` // line at the other end
	Symbol    string `json:"symbol,omitempty"`    // the name that crosses
}

// Lit is a pair of stations the changed lines cross between, with the reasons.
type Lit struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Why   []Why  `json:"why"`
	Total int    `json:"total"` // reasons found, of which Why keeps the first few
}

// Edge is a line between two stations. Lit and Why are set only when the PR's
// changed lines were traced (Report.Traced).
type Edge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Label    string `json:"label,omitempty"`
	Lit      bool   `json:"lit"`
	Why      []Why  `json:"why,omitempty"`
	WhyTotal int    `json:"whyTotal,omitempty"`
	// Set by ApplyVerify: how well the code backs the line (solid, package,
	// imported, declared, external, unproven, asserted, reversed) and its prov key.
	Status string `json:"status,omitempty"`
	Prov   string `json:"prov,omitempty"`
	// Set by ApplyBefore: the same line's status on the PR's base commit.
	Before string `json:"before,omitempty"`
}

// Gap is a connection the code has that the station file does not list.
type Gap struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Package  bool   `json:"package,omitempty"` // an import of an outside service's package
	Reverse  bool   `json:"reverse,omitempty"` // the file lists the opposite direction
	File     string `json:"file,omitempty"`    // one place that shows it
	Line     int    `json:"line,omitempty"`
	Total    int    `json:"total,omitempty"` // how many places
	Lit      bool   `json:"lit"`             // this PR's changed lines cross it
	Why      []Why  `json:"why,omitempty"`
	WhyTotal int    `json:"whyTotal,omitempty"`
	// Set by ApplyBefore: the code already connected the two on the base commit.
	Before bool `json:"before,omitempty"`
}

// Cover is a changed function and the test files that reference it: directly
// (call it, or mention it), or through another function in the same file that
// calls it (Via names those). A test that reaches it any other way is not
// counted, so no tests here does not mean untested.
type Cover struct {
	File  string   `json:"file"`
	Def   string   `json:"def"`
	Line  int      `json:"line"`            // the first changed line in it
	Start int      `json:"start,omitempty"` // where the function begins and ends, so the page can colour its lines
	End   int      `json:"end,omitempty"`
	Tests []string `json:"tests,omitempty"`
	Via   []string `json:"via,omitempty"` // same-file functions that call it and that tests reference
}

// Verdict is the status of one line of the station file.
type Verdict struct {
	From, To, Status, Prov string
}

// Ambiguous is a changed file claimed by more than one station. It can only
// happen for a deleted file, because the checker rejects double claims on
// files that exist.
type Ambiguous struct {
	Change   repo.Change `json:"change"`
	Stations []string    `json:"stations"`
}

// Report is the match of one PR against one station file.
type Report struct {
	Base string `json:"base"`
	Head string `json:"head"`
	// PR is set by `diffora view`: the pull request this report is for.
	PR        *PR           `json:"pr,omitempty"`
	Stations  []Station     `json:"stations"` // every station, in file order
	Edges     []Edge        `json:"edges"`
	Unowned   []repo.Change `json:"unowned"`
	Ambiguous []Ambiguous   `json:"ambiguous"`
	Hidden    int           `json:"hidden"` // changed files matched by hide
	// HiddenFiles are those files: off the map, but still listed in the Classic tab.
	HiddenFiles []repo.Change `json:"hiddenFiles,omitempty"`
	Total       int           `json:"total"` // all changed files

	// Diffs holds each changed file's diff text, for the page. Only `map` fills it.
	Diffs map[string]repo.FileDiff `json:"diffs,omitempty"`

	// Conflicts is what merging the PR into the base tip would leave to resolve.
	// Only `map` fills it.
	Conflicts *repo.Conflicts `json:"conflicts,omitempty"`

	// Lines is every text file's line count at the PR's head, for sizing the map.
	// Only `map` fills it.
	Lines map[string]int `json:"lines,omitempty"`

	// Graph is the file-level graph around the changed code, and Files the text of
	// the changed files and the files in the graph, so the page can show a file
	// in full. Only `map` fills them.
	Graph []FileEdge        `json:"graph,omitempty"`
	Files map[string]string `json:"files,omitempty"`

	// Stories is the review route an LLM wrote: the change grouped by intent.
	// Only `map` fills it, and only when an LLM was reachable.
	Stories []Story `json:"stories,omitempty"`

	// Review is the LLM's read of the whole change: a summary, risks pinned to
	// code, and a recommendation. Written in the same pass as Stories.
	Review *Review `json:"review,omitempty"`

	// Tour says where the route and review came from: a review file the author
	// can edit.
	Tour *Tour `json:"tour,omitempty"`

	// Set by ApplyTrace.
	Traced       bool    `json:"traced"`                 // changed lines were followed to callers and callees
	Unlisted     []Lit   `json:"unlisted,omitempty"`     // crossings with no line in the station file
	Untraced     []Why   `json:"untraced,omitempty"`     // uses in changed code that could not be traced
	Unattributed int     `json:"unattributed,omitempty"` // changed ranges with lines outside any definition or import
	Loose        []Loose `json:"loose,omitempty"`        // those lines, as runs
	// Set by ApplyVerify.
	Verified bool `json:"verified"`
	// BeforeKnown: the base commit was scanned too, so Edge.Before and Gap.Before
	// say how the connections changed. Set by ApplyBefore.
	BeforeKnown bool  `json:"beforeKnown,omitempty"`
	Missing     []Gap `json:"missing,omitempty"`
	// Set by the trace.
	Covers []Cover `json:"covers,omitempty"`
}

// Story is one step of the review route: a piece of the change that belongs
// together, in plain words, with the changed files it covers and the stations
// those files sit in.
type Story struct {
	Title    string   `json:"title"`
	Why      string   `json:"why"`
	Files    []string `json:"files"`
	Stations []string `json:"stations,omitempty"`
}

// PR names a GitHub pull request. Base and Head are its branch names, for display.
type PR struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url,omitempty"`
	Base   string `json:"base"`
	Head   string `json:"head"`
	// Stack is set when this PR is one of a stack (PRs whose branches build on
	// each other), bottom first. Empty for a PR on its own.
	Stack     []StackPR `json:"stack,omitempty"`
	StackBase string    `json:"stackBase,omitempty"` // the branch the bottom PR targets
}

// StackPR is one pull request of a stack.
type StackPR struct {
	Number  int    `json:"number"`
	Title   string `json:"title"`
	State   string `json:"state"` // "merged", "open" or "closed"
	Current bool   `json:"current,omitempty"`
}

// Tour is the review file behind the route.
type Tour struct {
	File string `json:"file,omitempty"` // path relative to the repo
}

// Review is what an LLM concluded about the change. Every item carries a source
// saying what it rests on, so a reader can check it.
type Review struct {
	Summary        string          `json:"summary,omitempty"`
	KeyChanges     []string        `json:"keyChanges,omitempty"`
	Decisions      []Decision      `json:"decisions,omitempty"`
	Risks          []Risk          `json:"risks,omitempty"`
	Recommendation *Recommendation `json:"recommendation,omitempty"`
	By             string          `json:"by,omitempty"` // which model wrote it
}

// Risk is one thing to look at twice, pinned to a function ("fn:path#name"),
// a changed line ("path:12") or a whole file ("path").
type Risk struct {
	Title  string `json:"title"`
	Text   string `json:"text"`
	At     string `json:"at"`
	Path   string `json:"path"`
	Name   string `json:"name,omitempty"`
	Line   int    `json:"line,omitempty"`
	Source string `json:"source"`
}

// Decision is a question the reviewer has to settle, pinned like a Risk.
type Decision struct {
	Question string `json:"question"`
	Context  string `json:"context"`
	At       string `json:"at"`
	Path     string `json:"path"`
	Name     string `json:"name,omitempty"`
	Line     int    `json:"line,omitempty"`
	Source   string `json:"source"`
}

// Recommendation is the closing call: Verdict is "approve", "discuss" or "changes".
type Recommendation struct {
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
	Source  string `json:"source"`
}

// FileEdge says file A uses file B: it imports it, or calls into it (Call).
type FileEdge struct {
	A    string `json:"a"`
	B    string `json:"b"`
	Call bool   `json:"call,omitempty"`
}

// Loose is a run of changed lines outside every definition and import.
type Loose struct {
	File  string `json:"file"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// ApplyTrace records which lines the changed code crosses. Lines in the
// station file are marked lit; crossings with no line are kept in Unlisted.
func (r *Report) ApplyTrace(lits []Lit, untraced []Why, unattributed int, loose []Loose) {
	r.Traced = true
	r.Untraced = untraced
	r.Unattributed = unattributed
	r.Loose = loose
	at := map[[2]string]int{}
	for i, e := range r.Edges {
		at[[2]string{e.From, e.To}] = i
	}
	for _, l := range lits {
		if i, ok := at[[2]string{l.From, l.To}]; ok {
			r.Edges[i].Lit, r.Edges[i].Why, r.Edges[i].WhyTotal = true, l.Why, l.Total
		} else {
			r.Unlisted = append(r.Unlisted, l)
		}
	}
}

// Lit returns the stations that have at least one changed file.
func (r Report) Lit() []Station {
	var lit []Station
	for _, s := range r.Stations {
		if len(s.Changes) > 0 {
			lit = append(lit, s)
		}
	}
	return lit
}

// Match places each change on the station whose globs match its path. A file
// matching hide is skipped; a file matching no station is Unowned; a file
// matching several is Ambiguous and counted on none of them.
func Match(res stations.Result, changes []repo.Change) (Report, error) {
	type compiled struct {
		idx  int
		pats []*glob.Pattern
	}
	rep := Report{Total: len(changes)}
	var owners []compiled
	for i, s := range res.Stations {
		rep.Stations = append(rep.Stations, Station{ID: s.ID, Name: s.Name, Group: s.Group, Outside: s.Outside, Changes: []repo.Change{}})
		if s.Outside {
			continue
		}
		c := compiled{idx: i}
		for _, g := range s.Files {
			p, err := glob.Compile(g)
			if err != nil {
				return rep, fmt.Errorf("station %s: %w", s.ID, err)
			}
			c.pats = append(c.pats, p)
		}
		owners = append(owners, c)
	}
	var hide []*glob.Pattern
	for _, g := range res.Hide {
		p, err := glob.Compile(g)
		if err != nil {
			return rep, fmt.Errorf("hide: %w", err)
		}
		hide = append(hide, p)
	}
	tests, err := symbols.NewTests(res.Tests, res.NotTests)
	if err != nil {
		return rep, err
	}
	rep.Edges = []Edge{}
	for _, e := range res.Edges {
		rep.Edges = append(rep.Edges, Edge{From: e.From, To: e.To, Label: e.Label})
	}
	rep.Unowned = []repo.Change{}
	rep.Ambiguous = []Ambiguous{}

	for _, ch := range changes {
		ch.Test = tests.IsTest(ch.Path)
		if matchAny(hide, ch.Path) {
			rep.Hidden++
			rep.HiddenFiles = append(rep.HiddenFiles, ch)
			continue
		}
		var hits []int
		for _, o := range owners {
			if matchAny(o.pats, ch.Path) {
				hits = append(hits, o.idx)
			}
		}
		switch len(hits) {
		case 0:
			rep.Unowned = append(rep.Unowned, ch)
		case 1:
			rep.Stations[hits[0]].Changes = append(rep.Stations[hits[0]].Changes, ch)
		default:
			a := Ambiguous{Change: ch}
			for _, h := range hits {
				a.Stations = append(a.Stations, rep.Stations[h].ID)
			}
			rep.Ambiguous = append(rep.Ambiguous, a)
		}
	}
	for i := range rep.Stations {
		sortChanges(rep.Stations[i].Changes)
	}
	sortChanges(rep.Unowned)
	return rep, nil
}

// ApplyFiles lists, for each station, the files it owns that the PR did not change.
// files is every file in the repo at the PR's head. A file that hide covers, that
// no station or more than one station owns, or that is a test file is left out.
func (r *Report) ApplyFiles(res stations.Result, files []string) error {
	changed := map[string]bool{}
	for _, st := range r.Stations {
		for _, c := range st.Changes {
			changed[c.Path] = true
		}
	}
	for _, c := range r.Unowned {
		changed[c.Path] = true
	}
	for _, a := range r.Ambiguous {
		changed[a.Change.Path] = true
	}
	var hide []*glob.Pattern
	for _, g := range res.Hide {
		p, err := glob.Compile(g)
		if err != nil {
			return fmt.Errorf("hide: %w", err)
		}
		hide = append(hide, p)
	}
	tests, err := symbols.NewTests(res.Tests, res.NotTests)
	if err != nil {
		return err
	}
	type owner struct {
		idx  int
		pats []*glob.Pattern
	}
	var owners []owner
	for i, s := range res.Stations {
		if s.Outside || i >= len(r.Stations) {
			continue
		}
		o := owner{idx: i}
		for _, g := range s.Files {
			p, err := glob.Compile(g)
			if err != nil {
				return fmt.Errorf("station %s: %w", s.ID, err)
			}
			o.pats = append(o.pats, p)
		}
		owners = append(owners, o)
	}
	for _, f := range files {
		if changed[f] || tests.IsTest(f) || matchAny(hide, f) {
			continue
		}
		hit := -1
		n := 0
		for _, o := range owners {
			if matchAny(o.pats, f) {
				hit = o.idx
				n++
			}
		}
		if n == 1 {
			r.Stations[hit].Unchanged = append(r.Stations[hit].Unchanged, f)
		}
	}
	for i := range r.Stations {
		sort.Strings(r.Stations[i].Unchanged)
	}
	return nil
}

func matchAny(ps []*glob.Pattern, path string) bool {
	for _, p := range ps {
		if p.Match(path) {
			return true
		}
	}
	return false
}

func sortChanges(cs []repo.Change) {
	sort.Slice(cs, func(i, j int) bool { return cs[i].Path < cs[j].Path })
}

// ApplyVerify records how well the code backs each line and lists the lines
// the file lacks. A gap the PR's changed lines cross is marked lit, and a lit
// crossing that verify did not list becomes a gap too.
// ApplyBefore records how the station file's lines and the unlisted code
// connections stood on the base commit, scanned with the same station file.
// before holds the base verdicts; gaps the base's connections the file lacks.
func (r *Report) ApplyBefore(before []Verdict, gaps []Gap) {
	r.BeforeKnown = true
	st := map[[2]string]string{}
	for _, v := range before {
		st[[2]string{v.From, v.To}] = v.Status
	}
	for i, e := range r.Edges {
		r.Edges[i].Before = st[[2]string{e.From, e.To}]
	}
	had := map[[2]string]bool{}
	for _, g := range gaps {
		had[[2]string{g.From, g.To}] = true
	}
	for i, g := range r.Missing {
		r.Missing[i].Before = had[[2]string{g.From, g.To}]
	}
}

func (r *Report) ApplyVerify(verdicts []Verdict, gaps []Gap) {
	r.Verified = true
	at := map[[2]string]int{}
	for i, e := range r.Edges {
		at[[2]string{e.From, e.To}] = i
	}
	for _, v := range verdicts {
		if i, ok := at[[2]string{v.From, v.To}]; ok {
			r.Edges[i].Status, r.Edges[i].Prov = v.Status, v.Prov
		}
	}
	idx := map[[2]string]int{}
	for i, g := range gaps {
		idx[[2]string{g.From, g.To}] = i
	}
	for _, l := range r.Unlisted {
		k := [2]string{l.From, l.To}
		if i, ok := idx[k]; ok {
			gaps[i].Lit, gaps[i].Why, gaps[i].WhyTotal = true, l.Why, l.Total
		} else {
			gaps = append(gaps, Gap{From: l.From, To: l.To, Lit: true, Why: l.Why, WhyTotal: l.Total})
		}
	}
	r.Missing = gaps
}
