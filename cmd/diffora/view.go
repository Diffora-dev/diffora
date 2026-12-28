package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Diffora-dev/diffora/internal/gitaccess"
	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
	"github.com/Diffora-dev/diffora/internal/server"
	"github.com/Diffora-dev/diffora/internal/stationfile"
)

// hasStationFile reports whether a station file is available for the PR: at rev
// (when the PR or -stations-rev has one) or, as `map` itself allows, on disk.
func hasStationFile(dir, file, rev string, revExplicit bool) bool {
	if _, err := repo.Show(dir, rev, file); err == nil {
		return true
	}
	if revExplicit {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, file))
	return err == nil
}

// ensureStationFile makes sure `view` has a station file to work from. If there is
// none, it runs `init` on the repo's latest commit (HEAD of dir) first. It returns
// ok=false with an exit code when `view` should stop.
func ensureStationFile(dir, file, headRef, stationsRev, backend, model, claudeBin string, errw io.Writer) (code int, ok bool) {
	rev, explicit := headRef, false
	if stationsRev != "" {
		rev, explicit = stationsRev, true
	}
	if hasStationFile(dir, file, rev, explicit) {
		return 0, true
	}
	if explicit {
		return 0, true // init cannot create a file at a commit that already exists; map reports the problem
	}
	fmt.Fprintf(errw, "diffora: no station file (%s) for this PR; running `diffora init` on the latest commit first\n", file)
	args := []string{"-C", dir, "-out", file, "-backend", backend, "-claude-bin", claudeBin}
	if model != "" {
		args = append(args, "-model", model)
	}
	if c := runInit(context.Background(), args, errw, errw); c != 0 {
		fmt.Fprintf(errw, "diffora: init did not produce a usable station file (exit %d), so the PR page cannot be built. Fix the problems above or run `diffora init` yourself\n", c)
		return 2, false
	}
	return 0, true
}

// runView builds the whole page for one GitHub pull request. If the repo has no station
// file yet it runs `init` first. It asks `gh` for
// the PR's branches, fetches both ends into refs of its own (the working tree and
// current branch are left alone), then runs `map` on them.
func runView(args []string, out, errw io.Writer) int {
	spec := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		spec, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("view", flag.ContinueOnError)
	fs.SetOutput(errw)
	dir := fs.String("C", ".", "a clone of the repository the PR belongs to")
	remote := fs.String("remote", "origin", "the git remote that has the PR")
	outFile := fs.String("out", "", "where to write the page (default diffora-pr-<number>.html)")
	file := fs.String("file", stationfile.DefaultFile, "station file, relative to -C")
	stationsRev := fs.String("stations-rev", "", "commit to read the station file and file list from (default: the PR's head)")
	open := fs.Bool("open", false, "open the page in the default browser")
	noRoute := fs.Bool("no-route", false, "do not ask an LLM to write the review route")
	backend := fs.String("backend", "", "how to reach an LLM: auto, claude, api or openai (default: llm.backend in .diffora/config.yaml, else auto)")
	model := fs.String("model", os.Getenv("DIFFORA_MODEL"), "model for the api backend (default "+llm.DefaultModel+") or the openai backend (no default)")
	claudeBin := fs.String("claude-bin", "claude", "the claude command")
	reviewer := fs.Bool("reviewer", false, "show only the review file kept for this commit; never call an LLM")
	rescan := fs.Bool("rescan", false, "scan the code again even if a saved result exists")
	noTrace := fs.Bool("no-trace", false, "match files to stations only; do not follow changed lines to the lines they cross")
	edit := fs.Bool("edit", false, "serve the page on 127.0.0.1 so you can edit the map from it (give unowned files to a station, and more); saves go to the local station file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if spec == "" {
		spec = fs.Arg(0)
	}
	if spec == "" {
		fmt.Fprintln(errw, "usage: diffora view <PR number or URL> [-C dir] [-remote origin] [-out file.html] [-open]")
		return 2
	}
	if *edit && *stationsRev != "" {
		fmt.Fprintln(errw, "diffora: -edit cannot be used with -stations-rev: saves go to the station file on disk, but the page would keep reading it at that commit")
		return 2
	}

	ghArgs := []string{"pr", "view", spec, "--json", "number,title,url,baseRefName,headRefName"}
	raw, err := gitaccess.GHRun(*dir, ghArgs...)
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	var info struct {
		Number      int    `json:"number"`
		Title       string `json:"title"`
		URL         string `json:"url"`
		BaseRefName string `json:"baseRefName"`
		HeadRefName string `json:"headRefName"`
	}
	if err := json.Unmarshal(raw, &info); err != nil || info.Number == 0 || info.BaseRefName == "" {
		fmt.Fprintf(errw, "diffora: could not read the pull request from gh (%q)\n", strings.TrimSpace(string(raw)))
		return 2
	}

	baseRef := fmt.Sprintf("refs/diffora/pr/%d/base", info.Number)
	headRef := fmt.Sprintf("refs/diffora/pr/%d/head", info.Number)
	if _, err := repo.Git(*dir, "fetch", "--quiet", *remote,
		fmt.Sprintf("+refs/heads/%s:%s", info.BaseRefName, baseRef),
		fmt.Sprintf("+refs/pull/%d/head:%s", info.Number, headRef)); err != nil {
		fmt.Fprintf(errw, "diffora: could not fetch PR #%d from %s: %v\n", info.Number, *remote, err)
		return 2
	}
	sha, err := repo.Git(*dir, "rev-parse", headRef)
	if err != nil {
		fmt.Fprintf(errw, "diffora: could not read PR #%d's head commit: %v\n", info.Number, err)
		return 2
	}
	fmt.Fprintf(errw, "diffora: PR #%d %q: %s into %s\n", info.Number, info.Title, info.HeadRefName, info.BaseRefName)

	if code, ok := ensureStationFile(*dir, *file, headRef, *stationsRev, *backend, *model, *claudeBin, errw); !ok {
		return code
	}

	// The map (the scan behind the call graph) is built for the PR's head every
	// time; a saved result for the same commits is reused and says so.
	fmt.Fprintf(errw, "diffora: building the map for PR #%d at its latest commit\n", info.Number)

	target := *outFile
	if target == "" {
		target = fmt.Sprintf("diffora-pr-%d.html", info.Number)
	}
	mapArgs := []string{"-C", *dir, "-base", baseRef, "-head", headRef, "-file", *file, "-out", target, "-backend", *backend, "-claude-bin", *claudeBin}
	if *stationsRev != "" {
		mapArgs = append(mapArgs, "-stations-rev", *stationsRev)
	}
	if *model != "" {
		mapArgs = append(mapArgs, "-model", *model)
	}
	for flagName, on := range map[string]bool{"-no-route": *noRoute, "-reviewer": *reviewer, "-rescan": *rescan, "-no-trace": *noTrace} {
		if on {
			mapArgs = append(mapArgs, flagName)
		}
	}
	pr := &match.PR{Number: info.Number, Title: info.Title, URL: info.URL, Base: info.BaseRefName, Head: info.HeadRefName, SHA: strings.TrimSpace(string(sha))}
	pr.Stack, pr.StackBase = readStack(*dir, info.Number, info.Title, info.BaseRefName, info.HeadRefName)
	if !*edit {
		if *open {
			mapArgs = append(mapArgs, "-open")
		}
		code := runMapPR(mapArgs, out, errw, pr)
		if code == 0 {
			fmt.Fprintf(errw, "diffora: to give unowned files to a station from the page, run it with -edit\n")
		}
		return code
	}
	if code := runMapPR(mapArgs, out, errw, pr); code != 0 {
		return code
	}
	ref, err := prurl.Parse(strings.TrimPrefix(strings.TrimPrefix(info.URL, "https://"), "http://"))
	if err != nil {
		fmt.Fprintf(errw, "diffora: cannot serve the page for editing: %v\n", err)
		return 2
	}
	page, err := filepath.Abs(target)
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	// A rebuild after a save reads the review file kept for this commit and never asks an LLM again.
	rebuildArgs := append(append([]string{}, mapArgs...), "-reviewer")
	return server.ServeLocalEdit(*dir, *file, headRef, page, ref, func() error {
		if c := runMapPR(rebuildArgs, io.Discard, io.Discard, pr); c != 0 {
			return fmt.Errorf("building the page failed (exit %d)", c)
		}
		return nil
	}, *open, errw)
}

// readStack finds the PRs stacked around one PR: each PR whose head branch is the
// base of the one below it. It walks down from the PR to the PR that targets the
// trunk, and up through the PRs that target its head. It returns nil when the PR
// stands alone or when gh cannot list the PRs (the stack is a nicety).
func readStack(dir string, number int, title, base, head string) (stack []match.StackPR, trunk string) {
	raw, err := gitaccess.GHRun(dir, "pr", "list", "--state", "all", "--limit", "200", "--json", "number,title,state,baseRefName,headRefName")
	if err != nil {
		return nil, ""
	}
	var all []struct {
		Number      int    `json:"number"`
		Title       string `json:"title"`
		State       string `json:"state"`
		BaseRefName string `json:"baseRefName"`
		HeadRefName string `json:"headRefName"`
	}
	if json.Unmarshal(raw, &all) != nil {
		return nil, ""
	}
	entry := func(i int) match.StackPR {
		return match.StackPR{Number: all[i].Number, Title: all[i].Title, State: strings.ToLower(all[i].State)}
	}
	// find returns the newest PR (highest number) matching, other than the ones already in the stack.
	seen := map[int]bool{number: true}
	find := func(ok func(i int) bool) int {
		best := -1
		for i := range all {
			if !seen[all[i].Number] && ok(i) && (best < 0 || all[i].Number > all[best].Number) {
				best = i
			}
		}
		return best
	}
	var below []match.StackPR
	trunk = base
	for b := base; ; {
		i := find(func(i int) bool { return all[i].HeadRefName == b })
		if i < 0 {
			break
		}
		trunk = all[i].BaseRefName
		seen[all[i].Number] = true
		below = append([]match.StackPR{entry(i)}, below...)
		b = all[i].BaseRefName
	}
	var above []match.StackPR
	for h := head; ; {
		i := find(func(i int) bool { return all[i].BaseRefName == h && all[i].State != "CLOSED" })
		if i < 0 {
			break
		}
		seen[all[i].Number] = true
		above = append(above, entry(i))
		h = all[i].HeadRefName
	}
	if len(below)+len(above) == 0 {
		return nil, ""
	}
	cur := match.StackPR{Number: number, Title: title, State: "open", Current: true}
	stack = append(below, cur)
	stack = append(stack, above...)
	return stack, trunk
}
