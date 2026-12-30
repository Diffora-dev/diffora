// Package review checks a PR against the rules its base branch puts on stations
// and says whether it passes, is blocked, or a person has to be asked.
package review

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// Version is the version of the JSON result.
const Version = 1

// The outcomes of a review and the results of a finding.
const (
	Pass    = "pass"
	Block   = "block"
	Ask     = "ask"
	Comment = "comment"
)

const traceLimit = "Call tracing follows imports. It cannot follow calls made on variables or fields, so it cannot prove there are no other calls."

// openLimit names the gaps that are left open on purpose.
const openLimit = "Not seen: code started as another process or by a build tool, a call an allowed station makes for someone else, ruled code copied elsewhere or rewritten as it moves, and code in files Diffora does not know as code."

// Finding is one thing the review has to say.
type Finding struct {
	ID      string `json:"id"`     // the same for the same problem on a later commit
	Result  string `json:"result"` // block, ask or comment
	Rule    string `json:"rule,omitempty"`
	Mode    string `json:"mode,omitempty"` // the setting of the rule, or the strictest one of the rules a question is about
	Station string `json:"station,omitempty"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Proof   string `json:"proof"`
	Clears  string `json:"clears"` // what makes the finding go away
}

// Result is the review of one PR.
type Result struct {
	Version int    `json:"version"`
	Base    string `json:"base"`
	Head    string `json:"head"`
	// Outcome is what the review decides: pass, block or ask. A rule set to
	// report never holds it.
	Outcome string `json:"outcome"`
	// WouldBe is the outcome if every rule were set to block.
	WouldBe string `json:"wouldBe"`
	// Checked lists the rules this review could judge in full.
	Checked  []string        `json:"checked"`
	Findings []Finding       `json:"findings"`
	Limits   []string        `json:"limits"` // what the review cannot see
	unread   map[string]bool // rules that could not be checked in full
}

func id(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:6])
}

// ask adds a question that no rule's setting can silence.
func (r *Result) ask(file string, line int, proof, clears string) {
	r.Findings = append(r.Findings, Finding{ID: id(Ask, file, proof), Result: Ask, File: file, Line: line, Proof: proof, Clears: clears})
}

// askFor adds a question that matters to rules, and none when there are none.
func (r *Result) askFor(rules []ruleOn, file string, line int, proof, clears string) {
	if len(rules) == 0 {
		return
	}
	f := Finding{ID: id(Ask, file, proof), Result: Ask, Mode: "report", File: file, Line: line, Proof: proof, Clears: clears}
	if len(rules) == 1 {
		f.Rule, f.Station = rules[0].rule.ID, rules[0].station
	}
	if slices.ContainsFunc(rules, func(t ruleOn) bool { return t.rule.Block }) {
		f.Mode = "block"
	}
	r.Findings = append(r.Findings, f)
}

// unchecked is askFor for a question that leaves the rules not fully checked.
func (r *Result) unchecked(rules []ruleOn, file string, line int, proof, clears string) {
	for _, t := range rules {
		r.unread[t.rule.ID] = true
	}
	r.askFor(rules, file, line, proof, clears)
}

func (r *Result) decide() {
	r.Outcome, r.WouldBe = Pass, Pass
	for _, f := range r.Findings {
		if f.Result == Ask {
			if r.Outcome == Pass && f.Mode != "report" {
				r.Outcome = Ask
			}
			if r.WouldBe == Pass {
				r.WouldBe = Ask
			}
		}
		if f.Result == Block {
			r.WouldBe = Block
			if f.Mode == "block" {
				r.Outcome = Block
			}
		}
	}
	r.Checked = slices.DeleteFunc(set(r.Checked), func(id string) bool { return r.unread[id] })
}

// Run reviews base...head in the repo at dir. The rules and the station file
// come from base alone, never from the PR or the working tree. An error means
// the review could not start; anything that goes wrong later is an ask.
// note is something the caller should tell the user, or "". pick is called for
// a model only when a plain-word rule has to be judged; limit is the time all
// its answers together may take.
func Run(dir, base, head, file string, limit time.Duration, pick func() (llm.Model, error)) (r Result, note string, err error) {
	r = Result{Version: Version, Findings: []Finding{}, Checked: []string{}, Limits: []string{traceLimit, openLimit}, unread: map[string]bool{}}
	for _, rev := range []struct {
		name string
		dst  *string
	}{{base, &r.Base}, {head, &r.Head}} {
		out, err := repo.Git(dir, "rev-parse", "--verify", "--end-of-options", rev.name+"^{commit}")
		if err != nil {
			return r, "", fmt.Errorf("%q is not a commit: %w", rev.name, err)
		}
		*rev.dst = strings.TrimSpace(string(out))
	}
	out, err := repo.Git(dir, "merge-base", r.Base, r.Head)
	if err != nil {
		return r, "", fmt.Errorf("%s and %s have no common commit: %w", base, head, err)
	}
	fork := strings.TrimSpace(string(out))
	changes, err := repo.Changes(dir, r.Base, r.Head, "--ignore-submodules=none")
	if err != nil {
		return r, "", err
	}
	baseFiles, err := repo.Files(dir, r.Base)
	if err != nil {
		return r, "", err
	}
	r.stationFile(dir, fork, file)
	src, err := repo.Show(dir, r.Base, file)
	if err != nil {
		if _, herr := repo.Show(dir, r.Head, file); herr != nil {
			return r, "", fmt.Errorf("cannot read %s at %s: %w", file, base, err)
		}
		r.decide()
		return r, fmt.Sprintf("%s is not on %s, so there are no rules to check", file, base), nil
	}
	sres := stations.Check(string(src), baseFiles)
	switch {
	case sres.Errors() > 0:
		p := sres.FirstError()
		r.ask(file, p.Line, fmt.Sprintf("the base branch's station file has errors, so its rules cannot be trusted: %s: %s", p.Code, p.Msg),
			"Fix the station file on the base branch; `diffora check` lists every error.")
	case len(changes) > 0 && slices.ContainsFunc(sres.Stations, func(s stations.Station) bool { return len(s.Rules) > 0 }):
		r.check(dir, fork, sres, changes, limit, pick)
	}
	r.decide()
	return r, "", nil
}

// check adds the findings of the rules in sres for the PR's changes.
func (r *Result) check(dir, fork string, sres stations.Result, changes []repo.Change, limit time.Duration, pick func() (llm.Model, error)) {
	is, err := readCode(dir, r.Head, sres)
	var was *code
	if err == nil {
		was, err = readCode(dir, fork, sres)
	}
	var moved map[string]string
	if err == nil {
		moved, err = renames(dir, r.Base, r.Head)
	}
	if err != nil {
		var all []ruleOn
		for _, s := range sres.Stations {
			for _, rule := range s.Rules {
				all = append(all, ruleOn{s.ID, rule})
			}
		}
		r.askFor(all, "", 0, "could not read the code: "+err.Error(), "Run the review again once the cause is fixed, or have a person read the change.")
		return
	}
	p := &pullRequest{dir: dir, base: r.Base, fork: fork, head: r.Head, was: was, is: is, changes: changes, moved: moved, changed: map[string]bool{}}
	for _, c := range changes {
		p.changed[c.Path] = true
	}
	r.unreadable(p)
	r.movedOut(p)
	r.resolution(p)
	r.judge(p, limit, pick)
	if is.ix == nil {
		return
	}
	for _, s := range sres.Stations {
		for _, rule := range s.Rules {
			if rule.Must == "" {
				r.Checked = append(r.Checked, rule.ID)
			}
		}
	}
	r.compare(p)
}

// pullRequest is the change under review.
type pullRequest struct {
	dir, base, fork, head string
	was, is               *code
	changes               []repo.Change
	changed               map[string]bool
	moved                 map[string]string // old path to new path
}

// renames maps old path to new path.
func renames(dir, base, head string) (map[string]string, error) {
	out, err := repo.Git(dir, "diff", "--name-status", "-z", "-M", "-l0", "--diff-filter=R", base+"..."+head)
	if err != nil {
		return nil, err
	}
	toks := strings.Split(string(out), "\x00")
	moved := map[string]string{}
	for i := 0; i+2 < len(toks); i += 3 {
		moved[toks[i+1]] = toks[i+2]
	}
	return moved, nil
}
