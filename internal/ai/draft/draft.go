// Package draft asks an LLM to write a first station file for a repo, checks
// the draft with the station checker, and asks for repairs when needed.
package draft

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/Diffora-dev/diffora/internal/ai/prompts"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// Prompt is the drafting prompt.
var Prompt = prompts.StationDraft

// Request is one drafting call.
type Request struct {
	Prompt string
	Dir    string // repo directory
	Log    *Log   // may be nil
}

// Backend sends a request to an LLM and returns its reply text.
type Backend interface {
	Name() string
	Draft(ctx context.Context, req Request) (string, error)
}

// Completer sends one prompt and returns the reply, with no repo exploration.
// ModelName names what answered, for keying a cache.
type Completer interface {
	Name() string
	ModelName() string
	Complete(ctx context.Context, prompt string, lg *Log) (string, error)
}

// Outcome is the final draft and how it checked.
type Outcome struct {
	YAML   string
	Result stations.Result
	Rounds int // repair rounds used
}

var fenceRE = regexp.MustCompile("(?s)```(?:yaml|yml)?[ \t]*\n(.*?)```")

// ExtractYAML pulls the station file out of a reply.
func ExtractYAML(reply string) (string, error) {
	if m := fenceRE.FindStringSubmatch(reply); m != nil {
		return strings.TrimSpace(m[1]) + "\n", nil
	}
	if t := strings.TrimSpace(reply); strings.HasPrefix(t, "stations:") {
		return t + "\n", nil
	}
	return "", errors.New("the reply did not contain a yaml block")
}

// Run drafts a station file, checks it against files, and repairs it up to
// maxRepairs times. Progress lines go to progress and a full record goes to
// lg; either may be nil.
func Run(ctx context.Context, b Backend, dir string, files []string, maxRepairs int, progress io.Writer, lg *Log) (Outcome, error) {
	say := func(format string, args ...any) {
		if progress != nil {
			fmt.Fprintf(progress, format+"\n", args...)
		}
	}
	prompt := Prompt
	var out Outcome
	for round := 0; ; round++ {
		say("Drafting with %s (round %d)...", b.Name(), round+1)
		lg.Printf("round %d: calling %s (%d bytes of prompt, %d repo files)", round+1, b.Name(), len(prompt), len(files))
		lg.Block(fmt.Sprintf("prompt, round %d", round+1), prompt)
		began := time.Now()
		reply, err := b.Draft(ctx, Request{Prompt: prompt, Dir: dir, Log: lg})
		if err != nil {
			lg.Printf("round %d: the call failed after %s: %v", round+1, time.Since(began).Round(time.Millisecond), err)
			return out, err
		}
		lg.Printf("round %d: reply received in %s (%d bytes)", round+1, time.Since(began).Round(time.Millisecond), len(reply))
		lg.Block(fmt.Sprintf("reply, round %d", round+1), reply)
		y, err := ExtractYAML(reply)
		if err != nil {
			lg.Printf("round %d: %v", round+1, err)
			if round >= maxRepairs {
				return out, err
			}
			prompt = Prompt + "\n\nYour previous reply had no ```yaml block. Reply with the complete file in a single ```yaml block and nothing else."
			out.Rounds++
			continue
		}
		y = Normalize(y)
		res := stations.Check(y, files)
		out = Outcome{YAML: y, Result: res, Rounds: round}
		lg.Printf("round %d: checked the draft: %d stations, %d edges, %d errors, %d warnings, %d TODO(confirm)",
			round+1, len(res.Stations), len(res.Edges), res.Errors(), res.Warnings(), res.TodoCount)
		for _, p := range res.Problems {
			lg.Printf("  %-7s line %-3d %-20s %s", p.Level, p.Line, p.Code, p.Msg)
		}
		issues := repairIssues(res)
		if len(issues) == 0 || round >= maxRepairs {
			lg.Printf("done after %d repair rounds with %d remaining issues", round, len(issues))
			return out, nil
		}
		lg.Printf("round %d: %d issues will be sent back for repair", round+1, len(issues))
		say("The draft has %d problems; asking for a fix.", len(issues))
		prompt = repairPrompt(y, issues)
	}
}

const maxListed = 40

func repairIssues(r stations.Result) []string {
	var issues []string
	unowned := 0
	for _, p := range r.Problems {
		switch {
		case p.Level == stations.Error:
			loc := ""
			if p.Line > 0 {
				loc = fmt.Sprintf("line %d: ", p.Line)
			}
			issues = append(issues, fmt.Sprintf("%s%s: %s", loc, p.Code, p.Msg))
		case p.Code == "unowned-file":
			unowned++
			if unowned <= maxListed {
				issues = append(issues, "unowned-file: "+p.Msg+" matches no station and no hide glob")
			}
		}
	}
	if unowned > maxListed {
		issues = append(issues, fmt.Sprintf("...and %d more unowned files", unowned-maxListed))
	}
	return issues
}

func repairPrompt(prev string, issues []string) string {
	var b bytes.Buffer
	b.WriteString(Prompt)
	b.WriteString("\n\n## Your previous draft\n\n```yaml\n")
	b.WriteString(prev)
	b.WriteString("```\n\nThe checker found these problems. Fix them and reply with the complete corrected file in a single ```yaml block and nothing else.\n\n")
	for _, i := range issues {
		b.WriteString("- " + i + "\n")
	}
	if strings.Contains(strings.Join(issues, "\n"), "bad-yaml") {
		b.WriteString("\nbad-yaml means the file could not be read. The usual cause is a value with a comma or a colon in it: put every `label` and `name` in double quotes, for example `label: \"browses, publishes\"`.\n")
	}
	return b.String()
}

// Repair asks the backend to fix a station file the checker found errors in, up
// to maxRounds times, and returns the best file it reached (the input if the
// backend never answered usably). Outcome.Result is that file's check.
func Repair(ctx context.Context, b Backend, dir, yaml string, files []string, maxRounds int, progress io.Writer, lg *Log) (Outcome, error) {
	res := stations.Check(yaml, files)
	out := Outcome{YAML: yaml, Result: res}
	for round := 0; round < maxRounds && res.Errors() > 0; round++ {
		if progress != nil {
			fmt.Fprintf(progress, "Fixing the station file with %s (attempt %d)...\n", b.Name(), round+1)
		}
		reply, err := b.Draft(ctx, Request{Prompt: repairPrompt(out.YAML, repairIssues(res)), Dir: dir, Log: lg})
		if err != nil {
			return out, err
		}
		y, err := ExtractYAML(reply)
		if err != nil {
			continue
		}
		y = Normalize(y)
		next := stations.Check(y, files)
		if next.Errors() <= res.Errors() { // never keep a fix that made things worse
			out, res = Outcome{YAML: y, Result: next, Rounds: round + 1}, next
		}
	}
	return out, nil
}
