// Package metrics records how much a human changes the station file after
// `diffora init` drafts it, so the fix effort can be measured.
//
// Everything stays on the machine, in .diffora/metrics/ (git-ignored):
//
//	draft.yaml    the file exactly as init wrote it
//	events.jsonl  one line per init run: when, how long, backend, counts
//
// No source code is stored. The draft holds station names, globs and edge
// labels, so it is kept local like the run logs.
package metrics

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// Dir is the folder, relative to the repo root.
const Dir = ".diffora/metrics"

// InitEvent is one init run.
type InitEvent struct {
	At         time.Time `json:"at"`
	DurationMs int64     `json:"duration_ms"`
	Backend    string    `json:"backend"`
	Rounds     int       `json:"repair_rounds"`
	Stations   int       `json:"stations"`
	Edges      int       `json:"edges"`
	Groups     int       `json:"groups"`
	Errors     int       `json:"errors"`
	Warnings   int       `json:"warnings"`
	TODOs      int       `json:"todo_confirm"`
}

// Record stores the event and the draft. It overwrites draft.yaml: each init
// starts a new measurement.
func Record(repoDir string, e InitEvent, draftYAML string) error {
	d := filepath.Join(repoDir, Dir)
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	gi := filepath.Join(d, ".gitignore")
	if _, err := os.Stat(gi); err != nil {
		if err := os.WriteFile(gi, []byte("*\n"), 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(d, "draft.yaml"), []byte(draftYAML), 0o644); err != nil {
		return err
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(d, "events.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(line, '\n'))
	return err
}

// ErrNoDraft means no init run was recorded in this repo.
var ErrNoDraft = errors.New("no init run recorded here; run `diffora init` first")

// Last returns the most recent init event and its draft.
func Last(repoDir string) (InitEvent, string, error) {
	var last InitEvent
	f, err := os.Open(filepath.Join(repoDir, Dir, "events.jsonl"))
	if os.IsNotExist(err) {
		return last, "", ErrNoDraft
	}
	if err != nil {
		return last, "", err
	}
	defer f.Close()
	found := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e InitEvent
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			last, found = e, true
		}
	}
	if !found {
		return last, "", ErrNoDraft
	}
	b, err := os.ReadFile(filepath.Join(repoDir, Dir, "draft.yaml"))
	if err != nil {
		return last, "", ErrNoDraft
	}
	return last, string(b), nil
}

// Edits counts what changed between the draft and the current file.
type Edits struct {
	StationsAdded   []string `json:"stations_added"`
	StationsRemoved []string `json:"stations_removed"`
	Renamed         []string `json:"renamed"`       // same id, new name
	GroupChanged    []string `json:"group_changed"` // same id, new group
	FilesChanged    []string `json:"files_changed"` // same id, different globs
	EdgesAdded      []string `json:"edges_added"`   // "from->to"
	EdgesRemoved    []string `json:"edges_removed"`
	EdgesRelabeled  []string `json:"edges_relabeled"`
	HideChanged     bool     `json:"hide_changed"`
	Total           int      `json:"total"`
}

// Diff compares two parsed station files.
func Diff(draft, cur stations.Result) Edits {
	e := Edits{}
	d := map[string]stations.Station{}
	for _, s := range draft.Stations {
		d[s.ID] = s
	}
	c := map[string]stations.Station{}
	for _, s := range cur.Stations {
		c[s.ID] = s
		old, ok := d[s.ID]
		switch {
		case !ok:
			e.StationsAdded = append(e.StationsAdded, s.ID)
		default:
			if old.Name != s.Name {
				e.Renamed = append(e.Renamed, s.ID)
			}
			if old.Group != s.Group {
				e.GroupChanged = append(e.GroupChanged, s.ID)
			}
			if strings.Join(old.Files, "\x00") != strings.Join(s.Files, "\x00") {
				e.FilesChanged = append(e.FilesChanged, s.ID)
			}
		}
	}
	for id := range d {
		if _, ok := c[id]; !ok {
			e.StationsRemoved = append(e.StationsRemoved, id)
		}
	}
	de := map[string]string{}
	for _, x := range draft.Edges {
		de[x.From+"->"+x.To] = x.Label
	}
	ce := map[string]string{}
	for _, x := range cur.Edges {
		k := x.From + "->" + x.To
		ce[k] = x.Label
		if old, ok := de[k]; !ok {
			e.EdgesAdded = append(e.EdgesAdded, k)
		} else if old != x.Label {
			e.EdgesRelabeled = append(e.EdgesRelabeled, k)
		}
	}
	for k := range de {
		if _, ok := ce[k]; !ok {
			e.EdgesRemoved = append(e.EdgesRemoved, k)
		}
	}
	a, b := append([]string{}, draft.Hide...), append([]string{}, cur.Hide...)
	sort.Strings(a)
	sort.Strings(b)
	e.HideChanged = strings.Join(a, "\x00") != strings.Join(b, "\x00")
	for _, l := range []*[]string{&e.StationsAdded, &e.StationsRemoved, &e.Renamed, &e.GroupChanged, &e.FilesChanged, &e.EdgesAdded, &e.EdgesRemoved, &e.EdgesRelabeled} {
		sort.Strings(*l)
		e.Total += len(*l)
	}
	if e.HideChanged {
		e.Total++
	}
	return e
}

// Stats is the report `diffora stats` prints.
type Stats struct {
	Init       InitEvent `json:"init"`
	Edits      Edits     `json:"edits"`
	Changed    bool      `json:"changed"`             // the file differs from the draft in any way
	EditedAt   time.Time `json:"edited_at,omitempty"` // last time the file was saved
	ReviewSecs int64     `json:"review_seconds"`      // init finished -> last save; 0 if never edited
}

// Build computes stats for the repo. current is the file's text, modified its
// last-saved time; both come from disk.
func Build(ev InitEvent, draftYAML, current string, modified time.Time) Stats {
	dr := stations.Check(draftYAML, nil)
	cr := stations.Check(current, nil)
	st := Stats{Init: ev, Edits: Diff(dr, cr)}
	st.Changed = strings.TrimSpace(draftYAML) != strings.TrimSpace(current)
	if st.Changed {
		st.EditedAt = modified
		if end := ev.At.Add(time.Duration(ev.DurationMs) * time.Millisecond); modified.After(end) {
			st.ReviewSecs = int64(modified.Sub(end).Seconds())
		}
	}
	return st
}

// Text renders the stats for a person.
func (s Stats) Text() string {
	var b strings.Builder
	e := s.Edits
	fmt.Fprintf(&b, "Draft: %d stations, %d edges, %d groups (%s, %d repair rounds, drafted in %s)\n",
		s.Init.Stations, s.Init.Edges, s.Init.Groups, s.Init.Backend, s.Init.Rounds, (time.Duration(s.Init.DurationMs) * time.Millisecond).Round(time.Second))
	if !s.Changed {
		b.WriteString("Edits since the draft: none. The file is exactly what init wrote.\n")
		return b.String()
	}
	if e.Total == 0 {
		b.WriteString("Edits since the draft: none that change the map (comments or spacing only).\n")
	} else {
		fmt.Fprintf(&b, "Edits since the draft: %d\n", e.Total)
		line := func(label string, l []string) {
			if len(l) > 0 {
				fmt.Fprintf(&b, "  %-20s %d  %s\n", label, len(l), strings.Join(l, ", "))
			}
		}
		line("stations added", e.StationsAdded)
		line("stations removed", e.StationsRemoved)
		line("renamed", e.Renamed)
		line("group changed", e.GroupChanged)
		line("file globs changed", e.FilesChanged)
		line("edges added", e.EdgesAdded)
		line("edges removed", e.EdgesRemoved)
		line("edge labels changed", e.EdgesRelabeled)
		if e.HideChanged {
			b.WriteString("  hide list changed\n")
		}
	}
	if s.ReviewSecs > 0 {
		fmt.Fprintf(&b, "Wall-clock time from the draft to the last save: %s (includes any time away, so treat it as an upper bound).\n", (time.Duration(s.ReviewSecs) * time.Second).Round(time.Minute))
	}
	return b.String()
}
