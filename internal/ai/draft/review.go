package draft

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"github.com/Diffora-dev/diffora/internal/codeanalysis/verify"
	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// ReviewPrompt is the prompt for the second agent, the reviewer.
//
//go:embed review_prompt.md
var ReviewPrompt string

const maxCoverageFolders = 60

// CoverageReport lists the files no station or hide glob owns, grouped by
// folder, so a reviewer sees the whole gap and not just the first few files.
// It also says which of them look like noise (lockfiles, images, CI, docs)
// by fixed rules, as hints. It returns "" when everything is owned.
func CoverageReport(r stations.Result) string {
	byDir := map[string][]string{}
	total := 0
	for _, p := range r.Problems {
		if p.Code != "unowned-file" {
			continue
		}
		d := path.Dir(p.Msg)
		byDir[d] = append(byDir[d], p.Msg)
		total++
	}
	if total == 0 {
		return ""
	}
	dirs := make([]string, 0, len(byDir))
	for d := range byDir {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool {
		if len(byDir[dirs[i]]) != len(byDir[dirs[j]]) {
			return len(byDir[dirs[i]]) > len(byDir[dirs[j]])
		}
		return dirs[i] < dirs[j]
	})
	var b strings.Builder
	fmt.Fprintf(&b, "%d files match no station and no hide glob, in %d folders (largest first):\n", total, len(dirs))
	for i, d := range dirs {
		if i >= maxCoverageFolders {
			fmt.Fprintf(&b, "...and %d more folders\n", len(dirs)-i)
			break
		}
		files := byDir[d]
		sort.Strings(files)
		hint := ""
		if looksLikeNoise(files) {
			hint = "  [looks like noise: consider hide]"
		}
		fmt.Fprintf(&b, "- %s/ (%d files, e.g. %s)%s\n", d, len(files), path.Base(files[0]), hint)
	}
	return b.String()
}

var noiseDirs = map[string]bool{
	".github": true, ".circleci": true, ".idea": true, ".vscode": true, "docs": true, "doc": true,
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true, "__snapshots__": true,
	"testdata": true, "fixtures": true, "generated": true, "gen": true,
}

var noiseExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".svg": true, ".ico": true, ".woff": true, ".woff2": true,
	".lock": true, ".md": true, ".snap": true, ".map": true,
}

// looksLikeNoise is a fixed rule, not a judgment: every file in the folder is
// an asset, lockfile or note, or the folder has a conventional noise name.
func looksLikeNoise(files []string) bool {
	for _, seg := range strings.Split(path.Dir(files[0]), "/") {
		if noiseDirs[seg] {
			return true
		}
	}
	for _, f := range files {
		if !noiseExts[strings.ToLower(path.Ext(f))] {
			return false
		}
	}
	return true
}

func reviewPrompt(yaml, coverage, evidence string) string {
	var b bytes.Buffer
	b.WriteString(ReviewPrompt)
	b.WriteString("\n\n## Drafting prompt the drafter followed\n\n")
	b.WriteString(Prompt)
	b.WriteString("\n\n## The draft\n\n```yaml\n" + yaml + "```\n")
	if evidence != "" {
		b.WriteString("\n## Code scan of the draft's edges\n\n" + evidence)
	}
	if coverage != "" {
		b.WriteString("\n## Coverage report\n\n" + coverage)
	}
	return b.String()
}

const maxEvidenceSites = 2

// Evidence renders a verify report as text for the reviewer: one line per
// edge with its status and the first call sites, then the connections the
// code makes that the draft does not list.
func Evidence(rep verify.Report) string {
	var b strings.Builder
	for _, e := range rep.Edges {
		fmt.Fprintf(&b, "- %s -> %s (%q): %s", e.From, e.To, e.Label, e.Status)
		sites := e.Calls
		if len(sites) == 0 {
			sites = e.Imports
		}
		if e.Status == verify.Reversed {
			sites = e.Reverse
			b.WriteString(" (calls go to -> from)")
		}
		for i, s := range sites {
			if i >= maxEvidenceSites {
				break
			}
			fmt.Fprintf(&b, " [%s:%d]", s.File, s.Line)
		}
		if len(e.Manifests) > 0 {
			fmt.Fprintf(&b, " declared in %s", strings.Join(e.Manifests, ", "))
		}
		b.WriteString("\n")
	}
	if len(rep.Missing) > 0 {
		b.WriteString("\nConnections the code makes that the draft does not list:\n")
		for _, m := range rep.Missing {
			if len(m.Calls) == 0 {
				continue
			}
			fmt.Fprintf(&b, "- %s -> %s [%s:%d]\n", m.From, m.To, m.Calls[0].File, m.Calls[0].Line)
		}
	}
	if len(rep.Unclaimed) > 0 {
		b.WriteString("\nOutside packages the code imports that no outside station claims:\n")
		for _, u := range rep.Unclaimed {
			fmt.Fprintf(&b, "- %s (%d files)\n", u.Name, u.Files)
		}
	}
	return b.String()
}

func revisePrompt(yaml, critique string, issues []string) string {
	var b bytes.Buffer
	b.WriteString(Prompt)
	b.WriteString("\n\n## Your previous draft\n\n```yaml\n" + yaml + "```\n\n")
	b.WriteString("A reviewer audited your draft against the repo and the code scan, and suggests these corrections to stations, edges and coverage. Check each one in the repo before applying it; skip any that are wrong and keep the file valid. Reply with the complete revised file in a single ```yaml block and nothing else.\n\n")
	b.WriteString(critique + "\n")
	if len(issues) > 0 {
		b.WriteString("\nThe checker also found:\n\n")
		for _, i := range issues {
			b.WriteString("- " + i + "\n")
		}
	}
	return b.String()
}

// isNoChanges reports whether the reviewer found nothing to improve.
func isNoChanges(critique string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(critique)), "NO CHANGES")
}

// Refine is the second stage: a reviewer agent (reviewer, ideally a different
// provider from b) reads the draft and the
// coverage gaps and lists improvements, then the drafter revises. The revision
// replaces prev only if it is no worse: no more errors and no more unowned files.
// Any failure leaves prev in place, so a bad review never costs the first draft.
//
// evidence, when not nil, returns the code scan's verdict on a draft, from
// Evidence; it is how the reviewer learns which edges the code backs.
func Refine(ctx context.Context, b, reviewer llm.Model, dir string, files []string, prev Outcome, evidence func(Outcome) string, progress io.Writer, lg *llm.Log) Outcome {
	say := func(format string, args ...any) {
		if progress != nil {
			fmt.Fprintf(progress, format+"\n", args...)
		}
	}
	if prev.Result.Errors() > 0 {
		lg.Printf("review skipped: the draft still has errors")
		return prev
	}
	cov := CoverageReport(prev.Result)
	say("Reviewing the draft with %s...", reviewer.Name())
	ev := ""
	if evidence != nil {
		ev = evidence(prev)
	}
	prompt := reviewPrompt(prev.YAML, cov, ev)
	lg.Block("review prompt", prompt)
	critique, err := reviewer.Complete(ctx, llm.Request{Explore: true, Prompt: prompt, Dir: dir, Log: lg})
	if err != nil {
		lg.Printf("review failed, keeping the first draft: %v", err)
		say("The review failed (%v); keeping the first draft.", err)
		return prev
	}
	lg.Block("review reply", critique)
	if isNoChanges(critique) {
		say("The reviewer found nothing to change.")
		return prev
	}
	say("Revising the draft from the review...")
	rp := revisePrompt(prev.YAML, strings.TrimSpace(critique), repairIssues(prev.Result))
	lg.Block("revise prompt", rp)
	reply, err := b.Complete(ctx, llm.Request{Explore: true, Prompt: rp, Dir: dir, Log: lg})
	if err != nil {
		lg.Printf("revise failed, keeping the first draft: %v", err)
		return prev
	}
	lg.Block("revise reply", reply)
	y, err := ExtractYAML(reply)
	if err != nil {
		lg.Printf("revise: %v; keeping the first draft", err)
		return prev
	}
	y = Normalize(y)
	res := stations.Check(y, files)
	lg.Printf("revised draft: %d stations, %d edges, %d errors, %d unowned (was %d errors, %d unowned)",
		len(res.Stations), len(res.Edges), res.Errors(), unowned(res), prev.Result.Errors(), unowned(prev.Result))
	if res.Errors() > prev.Result.Errors() || unowned(res) > unowned(prev.Result) {
		say("The revision was worse than the first draft; keeping the first draft.")
		return prev
	}
	return Outcome{YAML: y, Result: res, Rounds: prev.Rounds + 1}
}

func unowned(r stations.Result) int {
	n := 0
	for _, p := range r.Problems {
		if p.Code == "unowned-file" {
			n++
		}
	}
	return n
}
