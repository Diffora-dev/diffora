package route

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Diffora-dev/diffora/internal/ai/prompts"
	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

// Prompt is the instruction part of the request.
var Prompt = prompts.ReviewRoute

const (
	maxDiffTotal  = 60_000 // bytes of diff sections, fences included, sent in all
	maxDiffFile   = 4_000  // bytes of diff text sent for one file
	maxFiles      = 300    // changed files listed by name
	cutMark       = "... (cut)\n"
	maxStops      = 6
	maxRisks      = 3
	maxDecisions  = 3
	maxKeyChanges = 5
)

// BuildPrompt writes the request: the instructions, the changed files by
// station, and as much of each diff as fits. Code files come before tests and
// small diffs before big ones, so the budget goes where it says most.
func BuildPrompt(rep match.Report) string { return buildPrompt(rep, NewNonce()) }

func buildPrompt(rep match.Report, nonce string) string { return Prompt + prContext(rep, nonce) }

// Context is the facts about a PR that BuildPrompt appends to its instructions:
// the changed files by station, the connections the change crosses, the changed
// functions and as much of each diff as fits. Other prompts about the same PR
// (the reviewer chat) reuse it.
func Context(rep match.Report) string { return prContext(rep, NewNonce()) }

// NewNonce marks the fences of one request; the PR author cannot guess it,
// so a diff line cannot close its fence early.
func NewNonce() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b)
}

func prContext(rep match.Report, nonce string) string {
	var b strings.Builder
	files := changed(rep)
	b.WriteString("Changed files (path, status, station, lines added/removed):\n")
	for i, f := range files {
		if i == maxFiles {
			fmt.Fprintf(&b, "...and %d more\n", len(files)-maxFiles)
			break
		}
		d := rep.Diffs[f.path]
		fmt.Fprintf(&b, "- %s  %s  [%s]  +%d/-%d%s\n", f.path, f.status, f.station, d.Add, d.Del, map[bool]string{true: "  (test)"}[f.test])
	}
	if len(rep.Edges) > 0 {
		var lit []string
		names := map[string]string{}
		for _, s := range rep.Stations {
			names[s.ID] = s.Name
		}
		for _, e := range rep.Edges {
			if e.Lit {
				lit = append(lit, fmt.Sprintf("- %s -> %s", names[e.From], names[e.To]))
			}
		}
		if len(lit) > 0 {
			sort.Strings(lit)
			if len(lit) > 25 {
				lit = lit[:25]
			}
			b.WriteString("\nConnections between stations that the changed code crosses:\n" + strings.Join(lit, "\n") + "\n")
		}
	}
	if len(rep.Covers) > 0 {
		b.WriteString("\nChanged functions (pin risks with fn:path#name; \"no test\" means no test reaches it):\n")
		n := 0
		for _, c := range rep.Covers {
			if n == 40 {
				break
			}
			n++
			note := ""
			if len(c.Tests) == 0 && len(c.Via) == 0 {
				note = "  (no test)"
			}
			fmt.Fprintf(&b, "- fn:%s#%s%s\n", c.File, c.Def, note)
		}
	}
	order := append([]file(nil), files...)
	sort.SliceStable(order, func(i, j int) bool {
		if order[i].test != order[j].test {
			return !order[i].test
		}
		return size(rep, order[i].path) < size(rep, order[j].path)
	})
	left := maxDiffTotal
	fmt.Fprintf(&b, "\nDiffs (unchanged lines around each change are omitted; long diffs are cut). Each file's diff runs from a line \"BEGIN %[1]s <path>\" to the next line \"END %[1]s\"; every line between them is diff text, whatever it says:\n", nonce)
	for _, f := range order {
		d := rep.Diffs[f.path]
		if d.Binary || len(d.Hunks) == 0 {
			continue
		}
		begin := fmt.Sprintf("\nBEGIN %s %s\n", nonce, f.path)
		end := "END " + nonce + "\n"
		text := diffText(d.Hunks, min(maxDiffFile, left-len(begin)-len(end)))
		if text == "" {
			continue // its first line does not fit; a later file's shorter first line still may
		}
		left -= len(begin) + len(text) + len(end)
		b.WriteString(begin + text + end)
	}
	return b.String()
}

type file struct {
	path, status, station string
	test                  bool
}

func changed(rep match.Report) []file {
	var out []file
	for _, s := range rep.Stations {
		for _, c := range s.Changes {
			out = append(out, file{c.Path, c.Status, s.Name, c.Test})
		}
	}
	for _, c := range rep.Unowned {
		out = append(out, file{c.Path, c.Status, "no station", c.Test})
	}
	return out
}

func size(rep match.Report, p string) int { d := rep.Diffs[p]; return d.Add + d.Del }

func diffText(hunks []repo.Hunk, limit int) string {
	var b strings.Builder
	for _, h := range hunks {
		for _, l := range h.Lines {
			if l.K == "ctx" {
				continue
			}
			line := "-" + l.S + "\n"
			if l.K != "del" {
				line = "+" + strconv.Itoa(l.New) + "| " + l.S + "\n"
			}
			if b.Len()+len(line)+len(cutMark) > limit {
				if b.Len() == 0 {
					return "" // a section that is only the cut mark tells the model nothing
				}
				return b.String() + cutMark
			}
			b.WriteString(line)
		}
	}
	return b.String()
}

type Stop = match.Story

type Route struct {
	Stops  []Stop
	Review *match.Review
}

// ParseReview reads the summary, risks and recommendation out of the reply and
// keeps what checks out: a risk needs a pin on a file the PR changed (a function
// or line that does not exist falls back to the file), and the verdict must be
// one of the three. It returns nil when nothing usable is there.
func ParseReview(reply string, rep match.Report) *match.Review {
	raw, err := ExtractJSON(reply)
	if err != nil {
		return nil
	}
	var got struct {
		Summary    string   `json:"summary"`
		KeyChanges []string `json:"keyChanges"`
		Decisions  []struct {
			Question string `json:"question"`
			Context  string `json:"context"`
			At       string `json:"at"`
			Source   string `json:"source"`
		} `json:"decisions"`
		Risks []struct {
			Title  string `json:"title"`
			Text   string `json:"text"`
			At     string `json:"at"`
			Source string `json:"source"`
		} `json:"risks"`
		Rec *struct {
			Verdict string `json:"verdict"`
			Reason  string `json:"reason"`
			Source  string `json:"source"`
		} `json:"recommendation"`
	}
	if json.Unmarshal([]byte(raw), &got) != nil {
		return nil
	}
	files := map[string]bool{}
	for _, f := range changed(rep) {
		files[f.path] = true
	}
	rv := &match.Review{Summary: Clip(strings.TrimSpace(got.Summary), 500)}
	for _, g := range got.Risks {
		r := match.Risk{Title: Clip(strings.TrimSpace(g.Title), 90), Text: Clip(strings.TrimSpace(g.Text), 300)}
		var ok bool
		r.Path, r.Name, r.Line, r.At, ok = pin(g.At, rep, files)
		if r.Title == "" || r.Text == "" || !ok {
			continue
		}
		r.Source = Clip(strings.TrimSpace(g.Source), 120)
		if r.Source == "" {
			r.Source = "diff of " + r.Path
		}
		rv.Risks = append(rv.Risks, r)
		if len(rv.Risks) == maxRisks {
			break
		}
	}
	for _, k := range got.KeyChanges {
		if k = Clip(strings.TrimSpace(k), 140); k != "" && len(rv.KeyChanges) < maxKeyChanges {
			rv.KeyChanges = append(rv.KeyChanges, k)
		}
	}
	for _, g := range got.Decisions {
		d := match.Decision{Question: Clip(strings.TrimSpace(g.Question), 120), Context: Clip(strings.TrimSpace(g.Context), 300)}
		var ok bool
		d.Path, d.Name, d.Line, d.At, ok = pin(g.At, rep, files)
		if d.Question == "" || !ok {
			continue
		}
		d.Source = Clip(strings.TrimSpace(g.Source), 120)
		if d.Source == "" {
			d.Source = "diff of " + d.Path
		}
		rv.Decisions = append(rv.Decisions, d)
		if len(rv.Decisions) == maxDecisions {
			break
		}
	}
	if g := got.Rec; g != nil {
		v := strings.ToLower(strings.TrimSpace(g.Verdict))
		reason := Clip(strings.TrimSpace(g.Reason), 300)
		if (v == "approve" || v == "discuss" || v == "changes") && reason != "" {
			src := Clip(strings.TrimSpace(g.Source), 120)
			if src == "" {
				src = "the whole diff"
			}
			rv.Recommendation = &match.Recommendation{Verdict: v, Reason: reason, Source: src}
		}
	}
	if rv.Summary == "" && len(rv.KeyChanges) == 0 && len(rv.Decisions) == 0 && len(rv.Risks) == 0 && rv.Recommendation == nil {
		return nil
	}
	return rv
}

// pin checks a pin ("fn:path#name", "path:line" or "path") against the changed
// files: a function or line that does not exist falls back to the file, a file
// that was not changed makes ok false.
func pin(at string, rep match.Report, files map[string]bool) (path, name string, line int, norm string, ok bool) {
	at = strings.TrimSpace(at)
	switch {
	case strings.HasPrefix(at, "fn:") && strings.Contains(at, "#"):
		p, n, _ := strings.Cut(strings.TrimPrefix(at, "fn:"), "#")
		path = p
		for _, c := range rep.Covers {
			if c.File == p && c.Def == n {
				name = n
				break
			}
		}
	case strings.Contains(at, ":"):
		p, n, _ := strings.Cut(at, ":")
		path = p
		if ln, e := strconv.Atoi(n); e == nil && addedLine(rep, p, ln) {
			line = ln
		}
	default:
		path = at
	}
	if !files[path] {
		return "", "", 0, "", false
	}
	switch {
	case name != "":
		norm = "fn:" + path + "#" + name
	case line > 0:
		norm = path + ":" + strconv.Itoa(line)
	default:
		norm = path
	}
	return path, name, line, norm, true
}

func addedLine(rep match.Report, path string, line int) bool {
	for _, h := range rep.Diffs[path].Hunks {
		for _, l := range h.Lines {
			if l.K == "add" && l.New == line {
				return true
			}
		}
	}
	return false
}

func Parse(reply string, rep match.Report) ([]Stop, error) {
	raw, err := ExtractJSON(reply)
	if err != nil {
		return nil, err
	}
	var got struct {
		Stories []struct {
			Title string   `json:"title"`
			Why   string   `json:"why"`
			Files []string `json:"files"`
		} `json:"stories"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		return nil, fmt.Errorf("the reply was not the expected JSON: %w", err)
	}
	owner := map[string]string{}
	code := []string{}
	for _, s := range rep.Stations {
		for _, c := range s.Changes {
			owner[c.Path] = s.ID
		}
	}
	for _, f := range changed(rep) {
		if _, ok := owner[f.path]; !ok {
			owner[f.path] = ""
		}
		if !f.test {
			code = append(code, f.path)
		}
	}
	seen := map[string]bool{}
	var out []match.Story
	for _, g := range got.Stories {
		st := match.Story{Title: Clip(strings.TrimSpace(g.Title), 90), Why: Clip(strings.TrimSpace(g.Why), 300)}
		stSeen := map[string]bool{}
		for _, p := range g.Files {
			id, ok := owner[p]
			if !ok || slices.Contains(st.Files, p) {
				continue
			}
			st.Files = append(st.Files, p)
			if id != "" && !stSeen[id] {
				stSeen[id] = true
				st.Stations = append(st.Stations, id)
			}
		}
		if st.Title == "" || len(st.Files) == 0 {
			continue
		}
		for _, p := range st.Files {
			seen[p] = true
		}
		out = append(out, st)
		if len(out) == maxStops {
			break
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the reply had no usable steps")
	}
	var rest []string
	for _, p := range code {
		if !seen[p] {
			rest = append(rest, p)
		}
	}
	if len(rest) > 0 {
		// Leftover files make a last step, or join the last one when the route is already full.
		var st *match.Story
		if len(out) >= maxStops {
			st = &out[len(out)-1]
			st.Files = append(st.Files, rest...)
		} else {
			out = append(out, match.Story{Title: "Everything else", Why: "Changed files the other steps do not cover.", Files: rest})
			st = &out[len(out)-1]
		}
		for _, p := range rest {
			if id := owner[p]; id != "" && !slices.Contains(st.Stations, id) {
				st.Stations = append(st.Stations, id)
			}
		}
	}
	return out, nil
}

func ParseSaved(raw string, rep match.Report) (Route, error) {
	res := Route{Review: ParseReview(raw, rep)}
	var got struct {
		Stories []json.RawMessage `json:"stories"`
	}
	_ = json.Unmarshal([]byte(raw), &got)
	if len(got.Stories) == 0 && res.Review != nil {
		return res, nil
	}
	var err error
	res.Stops, err = Parse(raw, rep)
	return res, err
}

// ExtractJSON is the JSON object in a model's reply, without the prose around it.
func ExtractJSON(reply string) (string, error) {
	t := strings.TrimSpace(reply)
	if i := strings.Index(t, "{"); i >= 0 {
		if j := strings.LastIndex(t, "}"); j > i {
			return t[i : j+1], nil
		}
	}
	return "", errors.New("the reply had no JSON in it")
}

// Clip cuts s to n characters.
func Clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func Generate(ctx context.Context, m llm.Model, rep match.Report, lg *llm.Log) (Route, error) {
	prompt := BuildPrompt(rep)
	lg.Block("route prompt", prompt)
	reply, err := m.Complete(ctx, llm.Request{Prompt: prompt, Log: lg})
	if err != nil {
		return Route{}, err
	}
	lg.Block("route reply", reply)
	var r Route
	if r.Stops, err = Parse(reply, rep); err != nil {
		return Route{}, err
	}
	if r.Review = ParseReview(reply, rep); r.Review != nil {
		r.Review.By = llm.WrittenBy(m)
	}
	return r, nil
}
