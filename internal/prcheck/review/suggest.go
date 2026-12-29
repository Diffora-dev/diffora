package review

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Diffora-dev/diffora/internal/ai/prompts"
	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/route"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

const (
	maxSuggestions = 8
	maxRuleText    = 300 // characters of a "must" sentence
	minQuote       = 20  // characters a quoted finding needs to count as evidence
	callExamples   = 3   // calls shown to the model for each pair of stations
)

type proposals struct {
	Rules []proposal `json:"rules"`
}

type proposal struct {
	Station  string     `json:"station"`
	ID       string     `json:"id"`
	Must     string     `json:"must"`
	Callers  []string   `json:"callers"` // nil when the rule is not a "who may call" one
	Why      string     `json:"why"`
	Evidence []evidence `json:"evidence"`
}

type evidence struct {
	File    string `json:"file"`
	Call    string `json:"call"`
	Finding string `json:"finding"`
}

func parseProposals(out string) (proposals, error) {
	var p proposals
	if parseJSON(out, &p) != nil || p.Rules == nil {
		return p, errors.New("the reply was not the expected JSON")
	}
	return p, nil
}

type suggestion struct {
	station  stations.Station
	rule     stations.Rule
	why      string
	evidence []string
}

// Suggest proposes rules for the station file at rev and returns text to print:
// each rule with its evidence and where to paste it. It writes nothing.
// findings is past review text, or "". dropped says why proposals were left out.
func Suggest(dir, rev, file, findings string, pick func() (llm.Model, error)) (out string, dropped []string, err error) {
	sha, err := repo.Git(dir, "rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", nil, fmt.Errorf("%q is not a commit: %w", rev, err)
	}
	rev = strings.TrimSpace(string(sha))
	src, err := repo.Show(dir, rev, file)
	if err != nil {
		return "", nil, fmt.Errorf("cannot read %s: %w", file, err)
	}
	files, err := repo.Files(dir, rev)
	if err != nil {
		return "", nil, err
	}
	sres := stations.Check(string(src), files)
	if sres.Errors() > 0 {
		return "", nil, fmt.Errorf("%s has errors; fix them first (`diffora check` lists them)", file)
	}

	// calls stays nil without a parser: nothing about who calls can be confirmed.
	var calls map[string][]call
	now, err := readCode(dir, rev, closed(sres))
	if err != nil {
		return "", nil, fmt.Errorf("could not scan the code: %w", err)
	}
	if now.ix != nil {
		calls = callsInto(now)
	}

	sections := []section{
		{"station file", file, string(src)},
		{"files, by station", "", fileList(sres, files, now.ix)},
		{"traced calls between stations", "", callList(sres, calls)},
	}
	if findings != "" {
		sections = append(sections, section{"past review findings", "", findings})
	}
	prompt := prompts.SuggestRules + "\n" + fence("The system follows.", route.NewNonce(), sections)
	if len(prompt) > maxRequest {
		// shortcut: no splitting or cutting; a repo too big for one request needs a shorter findings file or per-group runs.
		return "", nil, fmt.Errorf("the request is %d bytes and the limit is %d; pass a shorter findings file", len(prompt), maxRequest)
	}
	m, err := pick()
	if err != nil {
		return "", nil, err
	}
	reply, err := askModel(context.Background(), m, prompt, parseProposals)
	if err != nil {
		return "", nil, fmt.Errorf("the model gave no usable answer, twice: %w", err)
	}

	c := confirmer{sres: sres, calls: calls, files: map[string]bool{}, findings: oneLine(findings)}
	for _, f := range files {
		c.files[f] = true
	}
	lines := strings.Split(string(src), "\n")
	var kept []suggestion
	for _, p := range reply.Rules {
		drop := func(why string) {
			dropped = append(dropped, "dropped "+strconv.Quote(clip(p.ID))+" on station "+strconv.Quote(clip(p.Station))+": "+why)
		}
		if len(kept) == maxSuggestions {
			drop(fmt.Sprintf("only the first %d are kept", maxSuggestions))
			continue
		}
		s, err := c.confirm(p)
		if err == nil {
			err = pastes(lines, file, files, sres, append(slices.Clone(kept), s))
		}
		if err != nil {
			drop(err.Error())
			continue
		}
		kept = append(kept, s)
	}
	return report(lines, file, rev, kept, calls == nil), dropped, nil
}

// closed is sres with every station closed to all others.
func closed(sres stations.Result) stations.Result {
	sres.Stations = slices.Clone(sres.Stations)
	for i := range sres.Stations {
		sres.Stations[i].Rules = []stations.Rule{{}}
	}
	return sres
}

// callsInto lists, per station, the calls into it from anywhere else. c is read
// with every station closed.
func callsInto(c *code) map[string][]call {
	out := map[string][]call{}
	calls, _ := c.forbidden()
	for _, u := range calls {
		if !u.covered {
			out[u.station] = append(out[u.station], u)
		}
	}
	return out
}

func (c call) String() string {
	what := c.to
	if c.symbol != "" && c.symbol != "*" {
		what = c.symbol + " from " + c.to
	}
	return fmt.Sprintf("%s:%d uses %s", c.file, c.line, what)
}

func callList(sres stations.Result, calls map[string][]call) string {
	if calls == nil {
		return "Not traced: this build has no parser. Propose no \"callers\" rules.\n"
	}
	var b strings.Builder
	for _, s := range sres.Stations {
		var order []string
		by := map[string][]call{}
		for _, c := range calls[s.ID] {
			from := strings.Join(c.from, ", ")
			if from == "" {
				from = "a file no station owns"
			}
			if by[from] == nil {
				order = append(order, from)
			}
			by[from] = append(by[from], c)
		}
		for _, from := range order {
			fmt.Fprintf(&b, "%s is called by %s, %d times, for example:\n", s.ID, from, len(by[from]))
			for _, c := range by[from][:min(callExamples, len(by[from]))] {
				fmt.Fprintf(&b, "  %s\n", c)
			}
		}
	}
	return b.String()
}

func fileList(sres stations.Result, files []string, ix *symbols.Index) string {
	by := map[string][]string{}
	for _, f := range files {
		if id, _ := sres.Owner(f); id != "" && (ix == nil || !ix.IsTest(f)) && !strings.Contains(f, "\n") {
			by[id] = append(by[id], f)
		}
	}
	var b strings.Builder
	for _, s := range sres.Stations {
		if len(by[s.ID]) > 0 {
			fmt.Fprintf(&b, "%s:\n  %s\n", s.ID, strings.Join(by[s.ID], "\n  "))
		}
	}
	return b.String()
}

type confirmer struct {
	sres     stations.Result
	calls    map[string][]call
	files    map[string]bool
	findings string // on one line
}

// confirm checks one proposal against the code and corrects the callers of a
// "who may call" rule so that today's calls do not break it.
func (c confirmer) confirm(p proposal) (suggestion, error) {
	var s suggestion
	at := func(id string) int {
		return slices.IndexFunc(c.sres.Stations, func(s stations.Station) bool { return s.ID == id })
	}
	i := at(p.Station)
	if i < 0 {
		return s, errors.New("there is no such station")
	}
	s.station = c.sres.Stations[i]
	s.why = clip(oneLine(p.Why))
	s.rule = stations.Rule{ID: p.ID, Must: oneLine(p.Must)}
	if (s.rule.Must == "") == (p.Callers == nil) {
		return s, errors.New("a rule has \"callers\" or \"must\", one of the two")
	}
	if len([]rune(s.rule.Must)) > maxRuleText {
		return s, fmt.Errorf("the rule is over %d characters", maxRuleText)
	}
	if len(p.Evidence) == 0 {
		return s, errors.New("it has no evidence")
	}
	for _, e := range p.Evidence {
		switch {
		case e.File != "" && e.Call == "" && e.Finding == "":
			if !c.files[e.File] {
				return s, fmt.Errorf("there is no file %q", clip(e.File))
			}
			s.evidence = append(s.evidence, "file "+oneLine(e.File))
		case e.Call != "" && e.File == "" && e.Finding == "":
			j := slices.IndexFunc(c.calls[s.station.ID], func(u call) bool { return u.file+":"+strconv.Itoa(u.line) == e.Call })
			if j < 0 {
				return s, fmt.Errorf("there is no traced call %q into the station", clip(e.Call))
			}
			s.evidence = append(s.evidence, "call "+oneLine(c.calls[s.station.ID][j].String()))
		case e.Finding != "" && e.File == "" && e.Call == "":
			q := oneLine(e.Finding)
			if len([]rune(q)) < minQuote || !strings.Contains(c.findings, q) {
				return s, errors.New("its quote is not in the past findings")
			}
			s.evidence = append(s.evidence, "past finding "+strconv.Quote(clip(q)))
		default:
			return s, errors.New("an evidence item is a file, a call or a finding")
		}
	}
	if p.Callers == nil {
		return s, nil
	}
	if c.calls == nil {
		return s, errors.New("this build has no parser, so who calls the station cannot be checked")
	}
	if s.station.Outside && len(s.station.Packages) == 0 {
		return s, errors.New("an outside station with no packages has no calls to check")
	}
	if slices.ContainsFunc(s.station.Rules, func(r stations.Rule) bool { return r.Must == "" }) {
		return s, errors.New("the station already says who may call it")
	}
	for _, id := range p.Callers {
		if at(id) < 0 {
			return s, fmt.Errorf("there is no station %q to call it", clip(id))
		}
	}
	callers := slices.DeleteFunc(set(p.Callers), func(id string) bool { return id == s.station.ID })
	for _, u := range c.calls[s.station.ID] {
		if len(u.from) == 0 {
			return s, fmt.Errorf("a file no station owns already calls it (%s:%d)", u.file, u.line)
		}
		for _, from := range u.from {
			if from != s.station.ID && !slices.Contains(callers, from) {
				callers = append(callers, from)
				s.evidence = append(s.evidence, fmt.Sprintf("call %s (%s calls it today, so it is allowed)", oneLine(u.String()), from))
			}
		}
	}
	sort.Strings(callers)
	s.rule.Callers = callers
	return s, nil
}

func ruleYAML(r stations.Rule) string {
	what := "must: " + strconv.Quote(r.Must)
	if r.Must == "" {
		what = "callers: [" + strings.Join(r.Callers, ", ") + "]"
	}
	return "{id: " + r.ID + ", " + what + ", mode: report}"
}

// edit is one paste: with replace, lines take the place of line at; without,
// they go after it. Lines count from 1.
type edit struct {
	station string
	at      int
	replace bool
	lines   []string
}

// pasteEdits says where the suggestions go, last place first, so that each line
// number still holds when they are applied in order.
func pasteEdits(lines []string, kept []suggestion) []edit {
	var out []edit
	var seen []string
	for _, k := range kept {
		s := k.station
		if slices.Contains(seen, s.ID) {
			continue
		}
		seen = append(seen, s.ID)
		var mine []suggestion
		for _, o := range kept {
			if o.station.ID == s.ID {
				mine = append(mine, o)
			}
		}
		out = append(out, placeFor(lines, s, mine))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at > out[j].at })
	return out
}

func indent(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// blockEnd is the last line of the block item that starts on line n.
func blockEnd(lines []string, n int) int {
	end := n
	for i := n; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if indent(lines[i]) <= indent(lines[n-1]) {
			break
		}
		end = i + 1
	}
	return end
}

func placeFor(lines []string, s stations.Station, mine []suggestion) edit {
	var items []string
	var comments []string
	for _, k := range mine {
		items = append(items, ruleYAML(k.rule))
		kind := "who may call"
		if k.rule.Must != "" {
			kind = "plain words"
		}
		comments = append(comments, "# "+k.rule.ID+" ("+kind+"): "+k.why)
		for _, e := range k.evidence {
			comments = append(comments, "# evidence: "+e)
		}
	}
	line := lines[s.Line-1]
	flow := strings.HasPrefix(strings.TrimSpace(line), "- {")
	end := s.Line
	if !flow {
		end = blockEnd(lines, s.Line)
	}
	e := edit{station: s.ID}
	// A list written in brackets takes the new rules at its start.
	for i := s.Line; i <= end; i++ {
		if before, after, ok := strings.Cut(lines[i-1], "rules: ["); ok {
			sep := ""
			if len(s.Rules) > 0 {
				sep = ", "
			}
			e.at, e.replace = i, true
			e.lines = append(comments, before+"rules: ["+strings.Join(items, ", ")+sep+after)
			return e
		}
	}
	if flow {
		j := strings.LastIndex(line, "}")
		e.at, e.replace = s.Line, true
		e.lines = append(comments, line[:j]+", rules: ["+strings.Join(items, ", ")+"]"+line[j:])
		return e
	}
	var pad string
	if len(s.Rules) > 0 {
		last := s.Rules[len(s.Rules)-1].Line
		e.at, pad = blockEnd(lines, last), strings.Repeat(" ", indent(lines[last-1]))
	} else {
		e.at, pad = end, strings.Repeat(" ", indent(line)+4)
		e.lines = []string{strings.Repeat(" ", indent(line)+2) + "rules:"}
	}
	for _, c := range comments {
		e.lines = append(e.lines, pad+c)
	}
	for _, it := range items {
		e.lines = append(e.lines, pad+"- "+it)
	}
	return e
}

// pastes applies the edits to a copy of the file and runs the station checker on
// it, so nothing is printed that would not pass once pasted.
func pastes(lines []string, file string, files []string, old stations.Result, kept []suggestion) error {
	out := slices.Clone(lines)
	for _, e := range pasteEdits(lines, kept) {
		from := e.at
		if e.replace {
			from--
		}
		out = slices.Concat(out[:from:from], e.lines, out[e.at:])
	}
	now := stations.Check(strings.Join(out, "\n"), files)
	if now.Errors() > 0 {
		return fmt.Errorf("%s would not pass the checker with it: %s", file, now.FirstError().Msg)
	}
	_, was := rulesOf(old)
	_, is := rulesOf(now)
	for _, k := range kept {
		r, ok := is[ruleAt{k.station.ID, k.rule.ID}]
		if !ok || r.Block || r.Must != k.rule.Must || !slices.Equal(r.Callers, k.rule.Callers) {
			return errors.New("it cannot be written into the station file as it stands")
		}
	}
	if len(is) != len(was)+len(kept) {
		return errors.New("it cannot be written into the station file as it stands")
	}
	return nil
}

func report(lines []string, file, rev string, kept []suggestion, noParser bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Suggested rules for %s at %.12s. Nothing was changed.\n", file, rev)
	if len(kept) == 0 {
		b.WriteString("# No rule to suggest.\n")
	} else {
		b.WriteString("# Paste the ones you want; all are report-only. Each heading says where.\n" +
			"# Apply them in the order printed, so the line numbers stay right.\n")
	}
	if noParser {
		b.WriteString("# This build has no parser, so no \"who may call\" rule is suggested.\n")
	} else {
		b.WriteString("# " + traceLimit + "\n")
	}
	for _, e := range pasteEdits(lines, kept) {
		verb := "add after line"
		if e.replace {
			verb = "replace line"
		}
		fmt.Fprintf(&b, "\n# station %s: %s %d\n%s\n", e.station, verb, e.at, strings.Join(e.lines, "\n"))
	}
	return b.String()
}
