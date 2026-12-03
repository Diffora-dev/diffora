// Command diffora works with a repo's station file.
//
//	diffora init  [-C dir] [-out path] [-force] [-backend auto|claude|api|openai] [-model name] [-no-log] [-log-dir path] [-claude-bin path]
//	diffora check [-C dir] [-file path] [-sha rev] [-files-from list.txt]
//	diffora match -base rev [-head rev] [-C dir] [-file path] [-stations-rev rev] [-json]
//	diffora map   -base rev [-head rev] [-C dir] [-file path] [-stations-rev rev] [-out file.html] [-open]
//	diffora stats [-C dir] [-file path] [-json]
//	diffora verify [-C dir] [-file path] [-sites n] [-json]
//	diffora scan  [-C dir] [-file path] [-sites n] [-unresolved] [-from file [-name symbol]]
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Diffora-dev/diffora/internal/config"
	"github.com/Diffora-dev/diffora/internal/draft"
	"github.com/Diffora-dev/diffora/internal/filegraph"
	"github.com/Diffora-dev/diffora/internal/metrics"
	"github.com/Diffora-dev/diffora/internal/scan"
	"github.com/Diffora-dev/diffora/internal/story"
	"github.com/Diffora-dev/diffora/internal/tour"
	"github.com/Diffora-dev/diffora/internal/trace"
	"github.com/Diffora-dev/diffora/pkg/match"
	"github.com/Diffora-dev/diffora/pkg/page"
	"github.com/Diffora-dev/diffora/pkg/repo"
	"github.com/Diffora-dev/diffora/pkg/stations"
)

const defaultFile = ".diffora/stations.yaml"

// perCodeLimit caps how many problems of one code are printed.
const perCodeLimit = 20

// repairs is how many times init asks the model to fix its own draft.
const repairs = 2

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, errw io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "check":
			return runCheck(args[1:], out, errw)
		case "init":
			return runInit(context.Background(), args[1:], out, errw)
		case "match":
			return runMatch(args[1:], out, errw)
		case "map":
			return runMap(args[1:], out, errw)
		case "view":
			return runView(args[1:], out, errw)
		case "serve":
			return runServe(args[1:], out, errw)
		case "stats":
			return runStats(args[1:], out, errw)
		case "verify":
			return runVerify(args[1:], out, errw)
		case "scan":
			return runScan(args[1:], out, errw)
		}
	}
	fmt.Fprintln(errw, "usage:\n  diffora init  [-C dir] [-out path] [-force] [-backend auto|claude|api|openai] [-model name] [-no-log] [-log-dir path]\n  diffora check [-C dir] [-file path] [-sha rev] [-files-from list.txt]\n  diffora match -base rev [-head rev] [-C dir] [-file path] [-stations-rev rev] [-json]\n  diffora map   -base rev [-head rev] [-C dir] [-file path] [-stations-rev rev] [-out file.html] [-open]\n  diffora view  <PR number or URL> [-C dir] [-remote origin] [-out file.html] [-open] [-edit] [map flags]\n  diffora serve [-addr 127.0.0.1:8080] [-cache dir] [-backend auto|claude|api|openai] [-model name] [-no-stories] [-no-trace]\n  diffora stats [-C dir] [-file path] [-json]\n  diffora verify [-C dir] [-file path] [-sites n] [-json]\n  diffora scan  [-C dir] [-file path] [-sites n] [-unresolved] [-from file [-name symbol]]")
	return 2
}

// ---- check ----

func runCheck(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(errw)
	dir := fs.String("C", ".", "repo directory")
	file := fs.String("file", defaultFile, "station file, relative to -C")
	sha := fs.String("sha", "HEAD", "commit whose files are checked; when set, the station file is read from that commit too")
	filesFrom := fs.String("files-from", "", "read the repo file list from this text file (one path per line) instead of git")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	shaSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "sha" {
			shaSet = true
		}
	})

	var src []byte
	var err error
	if shaSet {
		src, err = repo.Show(*dir, *sha, *file)
	} else {
		src, err = os.ReadFile(filepath.Join(*dir, *file))
	}
	if err != nil {
		fmt.Fprintf(errw, "diffora: cannot read %s: %v\n", *file, err)
		return 2
	}

	var files []string
	if *filesFrom != "" {
		files, err = readList(*filesFrom)
	} else {
		files, err = repo.Files(*dir, *sha)
	}
	if err != nil {
		fmt.Fprintf(errw, "diffora: cannot list repo files: %v\n", err)
		return 2
	}

	res := stations.Check(string(src), files)
	report(out, *file, res)
	if res.Errors() > 0 {
		return 1
	}
	return 0
}

// ---- match ----

// perStationLimit caps how many files are listed under one station.
const perStationLimit = 10

// matchFlags are the flags match and map share.
type matchFlags struct {
	dir, file, base, head, stationsRev *string
	noTrace, rescan                    *bool
	// repair, when set, tries to fix a station file that has errors. It returns
	// the fixed text and where a copy was saved, or ok=false.
	repair func(src string, files []string, errw io.Writer) (fixed, savedAs string, ok bool)
}

func addMatchFlags(fs *flag.FlagSet) matchFlags {
	return matchFlags{
		dir:         fs.String("C", ".", "repo directory"),
		file:        fs.String("file", defaultFile, "station file, relative to -C"),
		base:        fs.String("base", "", "the branch or commit the PR merges into (required)"),
		head:        fs.String("head", "HEAD", "the PR's last commit"),
		stationsRev: fs.String("stations-rev", "", "commit to read the station file and file list from (default: -head)"),
		rescan:      fs.Bool("rescan", false, "scan the code again even if a saved result for this PR exists in .diffora/cache"),
		noTrace:     fs.Bool("no-trace", false, "match files to stations only; do not follow changed lines to the lines they cross"),
	}
}

// loadReport matches the PR's changed files to stations. It returns ok=false
// with an exit code when the command should stop: an error (2) or no changes (0).
func loadReport(f matchFlags, cmd string, errw io.Writer) (rep match.Report, code int, ok bool) {
	if *f.base == "" {
		fmt.Fprintf(errw, "diffora: %s needs -base (the branch the PR merges into, e.g. -base origin/main)\n", cmd)
		return rep, 2, false
	}
	dir, file := *f.dir, *f.file
	rev := *f.stationsRev
	if rev == "" {
		rev = *f.head
	}

	src, err := repo.Show(dir, rev, file)
	if err != nil && *f.stationsRev == "" {
		// Not committed yet (for example, init was just run): use the file on disk.
		if disk, derr := os.ReadFile(filepath.Join(dir, file)); derr == nil {
			fmt.Fprintf(errw, "diffora: note: %s is not committed at %s; using the file on disk\n", file, rev)
			src, err = disk, nil
		}
	}
	if err != nil {
		fmt.Fprintf(errw, "diffora: cannot read %s at %s: %v\n", file, rev, err)
		if *f.stationsRev == "" {
			fmt.Fprintf(errw, "diffora: this repo has no station file yet. Run `diffora init` in %s to create %s, then try again (it is also read from the working tree when the PR does not contain it)\n", dir, file)
		}
		return rep, 2, false
	}
	files, err := repo.Files(dir, rev)
	if err != nil {
		fmt.Fprintf(errw, "diffora: cannot list repo files at %s: %v\n", rev, err)
		return rep, 2, false
	}
	res := stations.Check(string(src), files)
	if res.Errors() > 0 && f.repair != nil {
		fmt.Fprintf(errw, "diffora: %s has %s; trying to fix it automatically\n", file, plural(res.Errors(), "problem"))
		if fixed, saved, ok := f.repair(string(src), files, errw); ok {
			fmt.Fprintf(errw, "diffora: fixed. Using the corrected station file for this review (a copy is saved as %s; commit it to make the fix permanent)\n", saved)
			src = []byte(fixed)
			res = stations.Check(fixed, files)
		}
	}
	if res.Errors() > 0 {
		fmt.Fprint(errw, explainProblems(file, res))
		return rep, 2, false
	}
	changes, err := repo.Changes(dir, *f.base, *f.head)
	if err != nil {
		fmt.Fprintf(errw, "diffora: cannot list changed files: %v\n", err)
		return rep, 2, false
	}
	if len(changes) == 0 {
		fmt.Fprintf(errw, "diffora: no files changed between %s and %s (compared as `git diff %s...%s`); nothing to match\n", *f.base, *f.head, *f.base, *f.head)
		return rep, 0, false
	}
	rep, err = match.Match(res, changes)
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return rep, 2, false
	}
	rep.Base, rep.Head = *f.base, *f.head
	if err := rep.ApplyFiles(res, files); err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return rep, 2, false
	}
	if cmd == "map" {
		if d, err := repo.DiffText(dir, *f.base, *f.head); err != nil {
			fmt.Fprintf(errw, "diffora: note: could not read the changed code (%v); the page will not show it\n", err)
		} else {
			rep.Diffs = d
		}
		if n, err := repo.LineCounts(dir, *f.head); err != nil {
			fmt.Fprintf(errw, "diffora: note: could not count lines (%v); the page will size files evenly\n", err)
		} else {
			rep.Lines = n
		}
	}
	// A PR's scan and trace are saved, so running map again on the same commits
	// and station file costs neither a scan nor an LLM call (-rescan forces one).
	var key string
	useCache := cmd == "map" && newParser != nil
	if useCache {
		var kok bool
		if key, kok = prCacheKey(dir, *f.base, *f.head, *f.stationsRev, src, *f.noTrace); !kok {
			useCache = false
		}
	}
	if useCache && !*f.rescan {
		if saved, ok := loadPRCache(dir, key); ok {
			saved.Base, saved.Head = *f.base, *f.head
			fmt.Fprintf(errw, "diffora: scan: saved result for this PR (.diffora/cache/%s.json); use -rescan to scan again\n", key)
			return saved, 0, true
		}
	}
	enrichReport(&rep, f, res, errw)
	if useCache && rep.Verified && rep.Diffs != nil {
		savePRCache(dir, key, rep)
	}
	return rep, 0, true
}

// addBefore scans the base commit with the head's station file and records how
// each connection stood there, so the page can show the map before the PR.
func addBefore(rep *match.Report, f matchFlags, res stations.Result, errw io.Writer) {
	sc, err := scan.RunAt(*f.dir, *f.base, res, newParser())
	if err != nil {
		fmt.Fprintf(errw, "diffora: note: could not scan the base commit (%v); the Before view is off\n", err)
		return
	}
	vr := verifyScan(res, sc)
	var verdicts []match.Verdict
	for _, e := range vr.Edges {
		verdicts = append(verdicts, match.Verdict{From: e.From, To: e.To, Status: string(e.Status)})
	}
	var gaps []match.Gap
	for _, m := range vr.Missing {
		gaps = append(gaps, match.Gap{From: m.From, To: m.To})
	}
	rep.ApplyBefore(verdicts, gaps)
}

// enrichReport scans the repo at the PR's head and adds what the code shows:
// the lines the changed code crosses, how well the code backs each line of the
// station file, and the lines the file lacks. When it cannot (no parser in this
// build, or the scan fails) it says so and leaves the station-level match as it was.
func enrichReport(rep *match.Report, f matchFlags, res stations.Result, errw io.Writer) {
	if newParser == nil {
		fmt.Fprintln(errw, "diffora: note: this build has no parser, so changed lines were not traced (stations only)")
		return
	}
	sc, err := scan.RunAt(*f.dir, *f.head, res, newParser())
	if err != nil {
		fmt.Fprintf(errw, "diffora: note: could not scan the code (%v); showing stations only\n", err)
		return
	}
	if !*f.noTrace {
		traceChanges(rep, f, res, sc, errw)
	}
	vr := verifyScan(res, sc)
	var verdicts []match.Verdict
	for _, e := range vr.Edges {
		verdicts = append(verdicts, match.Verdict{From: e.From, To: e.To, Status: string(e.Status), Prov: e.Prov})
	}
	var gaps []match.Gap
	for _, m := range vr.Missing {
		g := match.Gap{From: m.From, To: m.To, Package: m.Package, Reverse: m.Reverse, Total: len(m.Calls)}
		if len(m.Calls) > 0 {
			g.File, g.Line = m.Calls[0].File, m.Calls[0].Line
		}
		gaps = append(gaps, g)
	}
	rep.ApplyVerify(verdicts, gaps)
	if rep.Diffs != nil { // `map`: the page also shows the base commit (Before/After) and gets the file graph and texts
		addBefore(rep, f, res, errw)
		addFileGraph(rep, f, sc, errw)
	}
}

// addFileGraph adds the file-level graph around the changed code and the text
// of the files the page can open in full.
func addFileGraph(rep *match.Report, f matchFlags, sc scan.Result, errw io.Writer) {
	var changes []repo.Change
	for _, s := range rep.Stations {
		changes = append(changes, s.Changes...)
	}
	changes = append(changes, rep.Unowned...)
	rep.Graph = filegraph.Build(filegraph.Input{Index: sc.Index, Changes: changes, Edges: rep.Edges, Unlisted: rep.Unlisted})
	order := filegraph.Paths(rep.Graph, changes)
	blobs, err := repo.ReadFiles(*f.dir, *f.head, order)
	if err != nil {
		fmt.Fprintf(errw, "diffora: note: could not read file texts (%v); the page will show diffs only\n", err)
		return
	}
	rep.Files = filegraph.Texts(order, blobs)
}

func traceChanges(rep *match.Report, f matchFlags, res stations.Result, sc scan.Result, errw io.Writer) {
	ranges, err := repo.DiffLines(*f.dir, *f.base, *f.head)
	if err != nil {
		fmt.Fprintf(errw, "diffora: note: could not read changed lines (%v); showing stations only\n", err)
		return
	}
	var paths []string
	for p := range ranges {
		paths = append(paths, p)
	}
	trivial := map[string]map[int]bool{}
	if blobs, err := repo.ReadFiles(*f.dir, *f.head, paths); err == nil {
		for p, b := range blobs {
			trivial[p] = trace.TrivialLines(b)
		}
	}
	out := trace.Run(trace.Input{
		Index:   sc.Index,
		Changed: ranges,
		Trivial: func(file string, line int) bool { return trivial[file][line] },
		Outside: func(spec string) []string { return scan.OutsideFor(res.Stations, spec) },
	})
	rep.ApplyTrace(out.Lits, out.Untraced, out.Unattributed, out.Loose)
	rep.Covers = out.Covers
}

func runMatch(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("match", flag.ContinueOnError)
	fs.SetOutput(errw)
	f := addMatchFlags(fs)
	asJSON := fs.Bool("json", false, "print the match as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rep, code, ok := loadReport(f, "match", errw)
	if !ok {
		return code
	}

	if *asJSON {
		return writeJSON(out, errw, rep)
	}
	printMatch(out, rep)
	return 0
}

func printMatch(w io.Writer, r match.Report) {
	fmt.Fprintf(w, "%s...%s: %d files changed", r.Base, r.Head, r.Total)
	if r.Hidden > 0 {
		fmt.Fprintf(w, " (%d hidden)", r.Hidden)
	}
	fmt.Fprintln(w)
	lit := r.Lit()
	if len(lit) == 0 && len(r.Unowned) == 0 && len(r.Ambiguous) == 0 {
		// Every changed file was hidden.
		fmt.Fprintf(w, "No station is touched (%d stations in the map).\n", len(r.Stations))
		return
	}
	fmt.Fprintf(w, "%d of %d stations touched:\n", len(lit), len(r.Stations))
	for _, s := range lit {
		fmt.Fprintf(w, "  %-24s %s\n", s.ID, plural(len(s.Changes), "file"))
		listChanges(w, s.Changes)
	}
	if len(r.Unowned) > 0 {
		fmt.Fprintf(w, "  %-24s %s\n", "Unowned", plural(len(r.Unowned), "file"))
		listChanges(w, r.Unowned)
	}
	for _, a := range r.Ambiguous {
		fmt.Fprintf(w, "  warning: %s %s matches several stations (%s) and was not counted\n",
			a.Change.Status, a.Change.Path, strings.Join(a.Stations, ", "))
	}
	if r.Traced {
		printTrace(w, r)
	}
}

func printTrace(w io.Writer, r match.Report) {
	n := 0
	for _, e := range r.Edges {
		if e.Lit {
			n++
		}
	}
	fmt.Fprintf(w, "\n%d of %d lines crossed by the changed code:\n", n, len(r.Edges))
	for _, e := range r.Edges {
		if e.Lit {
			printLit(w, e.From, e.To, e.Why, e.WhyTotal)
		}
	}
	if len(r.Unlisted) > 0 {
		fmt.Fprintf(w, "\nCrossings with no line in the station file (%d):\n", len(r.Unlisted))
		for _, l := range r.Unlisted {
			printLit(w, l.From, l.To, l.Why, l.Total)
		}
	}
	if len(r.Untraced) > 0 {
		fmt.Fprintf(w, "\n%d uses in changed code could not be traced:\n", len(r.Untraced))
		for i, u := range r.Untraced {
			if i >= perStationLimit {
				fmt.Fprintf(w, "  ...and %d more\n", len(r.Untraced)-perStationLimit)
				break
			}
			fmt.Fprintf(w, "  %s:%d  %s (from %s)\n", u.File, u.Line, u.Symbol, u.Other)
		}
	}
	if len(r.Covers) > 0 {
		var bare []match.Cover
		for _, c := range r.Covers {
			if len(c.Tests) == 0 {
				bare = append(bare, c)
			}
		}
		fmt.Fprintf(w, "\n%d of %s referenced by a test, directly or through a function in the same file (any other route is not counted):\n", len(r.Covers)-len(bare), plural(len(r.Covers), "changed function"))
		for i, c := range bare {
			if i >= 2*perStationLimit {
				fmt.Fprintf(w, "  ...and %d more without a test\n", len(bare)-i)
				break
			}
			fmt.Fprintf(w, "  no test: %s:%d %s\n", c.File, c.Line, c.Def)
		}
	}
	if r.Unattributed > 0 {
		fmt.Fprintf(w, "\n%s of changed lines sit outside any function or import, so they light no line:\n", plural(r.Unattributed, "range"))
		for i, l := range r.Loose {
			if i >= 2*perStationLimit {
				fmt.Fprintf(w, "  ...and %d more\n", len(r.Loose)-i)
				break
			}
			if l.Start == l.End {
				fmt.Fprintf(w, "  %s:%d\n", l.File, l.Start)
			} else {
				fmt.Fprintf(w, "  %s:%d-%d\n", l.File, l.Start, l.End)
			}
		}
	}
}

func printLit(w io.Writer, from, to string, why []match.Why, total int) {
	fmt.Fprintf(w, "  %s -> %s\n", from, to)
	for _, y := range why {
		switch y.Kind {
		case "caller":
			fmt.Fprintf(w, "    %s:%d %s is used by %s:%d\n", y.File, y.Line, y.Def, y.Other, y.OtherLine)
		case "callee":
			fmt.Fprintf(w, "    %s:%d %s uses %s (%s:%d)\n", y.File, y.Line, y.Def, y.Symbol, y.Other, y.OtherLine)
		case "package":
			if y.Def == "" {
				fmt.Fprintf(w, "    %s:%d imports package %s\n", y.File, y.Line, y.Other)
			} else {
				fmt.Fprintf(w, "    %s:%d %s uses package %s\n", y.File, y.Line, y.Def, y.Other)
			}
		default:
			fmt.Fprintf(w, "    %s:%d imports %s\n", y.File, y.Line, y.Symbol)
		}
	}
	if total > len(why) {
		fmt.Fprintf(w, "    ...and %d more\n", total-len(why))
	}
}

func listChanges(w io.Writer, cs []repo.Change) {
	var code []repo.Change
	tests := 0
	for _, c := range cs {
		if c.Test {
			tests++
		} else {
			code = append(code, c)
		}
	}
	for i, c := range code {
		if i >= perStationLimit {
			fmt.Fprintf(w, "    ...and %d more\n", len(code)-perStationLimit)
			break
		}
		fmt.Fprintf(w, "    %s %s\n", c.Status, c.Path)
	}
	if tests > 0 {
		fmt.Fprintf(w, "    + %s\n", plural(tests, "test file"))
	}
}

// writeJSON prints v as indented JSON and returns the exit code.
func writeJSON(out, errw io.Writer, v any) int {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	return 0
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// ---- init ----

func runInit(ctx context.Context, args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(errw)
	dir := fs.String("C", ".", "repo directory")
	outFile := fs.String("out", defaultFile, "where to write the station file, relative to -C")
	force := fs.Bool("force", false, "overwrite an existing station file")
	backend := fs.String("backend", "auto", "auto, claude, api or openai (OpenAI-compatible; needs -model, OPENAI_API_KEY, optional OPENAI_BASE_URL)")
	model := fs.String("model", os.Getenv("DIFFORA_MODEL"), "model for the api or openai backend (api default "+draft.DefaultModel+"; openai has none)")
	claudeBin := fs.String("claude-bin", "claude", "the claude command")
	reviewBackend := fs.String("review-backend", "", "who reviews the draft: auto, codex, same or none (default: review.backend in .diffora/config.yaml, else auto)")
	reviewModel := fs.String("review-model", "", "model for the reviewer (default: review.model in the config)")
	codexBin := fs.String("codex-bin", "codex", "the codex command")
	noLog := fs.Bool("no-log", false, "do not write a run log (overrides "+config.File+")")
	logDir := fs.String("log-dir", "", "where to write the run log (overrides "+config.File+")")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	target := filepath.Join(*dir, *outFile)
	if _, err := os.Stat(target); err == nil && !*force {
		fmt.Fprintf(errw, "diffora: %s already exists; use -force to overwrite it\n", *outFile)
		return 2
	}
	files, err := repo.Files(*dir, "HEAD")
	if err != nil {
		fmt.Fprintf(errw, "diffora: %s is not a git repo with at least one commit: %v\n", *dir, err)
		return 2
	}
	b, err := pickBackend(*backend, os.Getenv("ANTHROPIC_API_KEY"), *model, *claudeBin)
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}

	cfg, err := config.Load(*dir)
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	if *logDir != "" { // asking for a folder on the command line also turns logging on
		cfg.LogDir = *logDir
		cfg.LogEnabled = true
	}
	// Pick and check the reviewer now, before any drafting time is spent.
	// A flag beats the config file, which beats the default.
	rvName, rvModel := cfg.ReviewBackend, cfg.ReviewModel
	if *reviewBackend != "" {
		rvName = *reviewBackend
	}
	if *reviewModel != "" {
		rvModel = *reviewModel
	}
	reviewer, rnote, rerr := pickReviewer(rvName, b, rvModel, *codexBin, codexReady)
	if rerr != nil {
		fmt.Fprintf(errw, "diffora: %v\n", rerr)
		return 2
	}
	if rnote != "" {
		fmt.Fprintf(errw, "Note: %s\n", rnote)
	}
	var lg *draft.Log
	logPath := ""
	if cfg.LogEnabled && !*noLog {
		ld, err := cfg.ResolveLogDir(*dir)
		if err != nil {
			fmt.Fprintf(errw, "diffora: %v\n", err)
			return 2
		}
		f, p, err := openLog(ld)
		if err != nil {
			fmt.Fprintf(errw, "diffora: cannot write a run log (%v); continuing without one\n", err)
		} else {
			defer f.Close()
			logPath = p
			lg = draft.NewLog(f, os.Getenv("ANTHROPIC_API_KEY"), os.Getenv("OPENAI_API_KEY"))
			lg.Printf("diffora init: dir=%s backend=%s repo files=%d", *dir, b.Name(), len(files))
			fmt.Fprintf(errw, "Logging to %s\n", p)
		}
	}

	started := time.Now()
	outcome, err := draft.Run(ctx, b, *dir, files, repairs, errw, lg)
	if err == nil {
		if reviewer == nil {
			fmt.Fprintln(errw, "Skipping the review.")
		} else {
			outcome = draft.Refine(ctx, b, reviewer, *dir, files, outcome, scanEvidence(*dir, files), errw, lg)
		}
	}
	took := time.Since(started)
	if err != nil {
		fmt.Fprintf(errw, "diffora: drafting failed: %v\n", err)
		if logPath != "" {
			fmt.Fprintf(errw, "See the log: %s\n", logPath)
		}
		return 2
	}
	if outcome.Result.Errors() == 0 {
		seedFromCode(*dir, files, &outcome, errw, lg)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	r := outcome.Result
	// A draft with errors is not a station file: every other command refuses
	// to run while one sits at the real path. Park it beside the real path.
	written := *outFile
	if r.Errors() > 0 {
		written = strings.TrimSuffix(*outFile, filepath.Ext(*outFile)) + ".draft" + filepath.Ext(*outFile)
	}
	if err := os.WriteFile(filepath.Join(*dir, written), []byte(outcome.YAML), 0o644); err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	if cfg.MetricsEnabled {
		groups := map[string]bool{}
		for _, st := range r.Stations {
			if st.Group != "" {
				groups[st.Group] = true
			}
		}
		ev := metrics.InitEvent{At: started.UTC(), DurationMs: took.Milliseconds(), Backend: b.Name(), Rounds: outcome.Rounds,
			Stations: len(r.Stations), Edges: len(r.Edges), Groups: len(groups), Errors: r.Errors(), Warnings: r.Warnings(), TODOs: r.TodoCount}
		if err := metrics.Record(*dir, ev, outcome.YAML); err != nil {
			fmt.Fprintf(errw, "diffora: cannot record fix-time metrics (%v); continuing\n", err)
		}
	}
	fmt.Fprintf(out, "Wrote %s: %d stations, %d edges (drafted with %s, %d repair rounds)\n",
		written, len(r.Stations), len(r.Edges), b.Name(), outcome.Rounds)
	report(out, written, r)
	if logPath != "" {
		fmt.Fprintf(out, "Run log: %s\n", logPath)
	}
	if r.Errors() > 0 {
		fmt.Fprintf(out, "The draft still has errors, so it was saved as %s and %s was not written.\nFix it by hand and rename it to %s, or run init again.\n", written, *outFile, *outFile)
		return 1
	}
	if _, isAPI := b.(draft.API); isAPI {
		fmt.Fprintln(out, "Note: the API backend could not explore the repo, so check the edges (each line names the file it came from).")
	}
	return 0
}

// openLog creates init-<timestamp>.log in the log folder ld, and a
// .gitignore there so logs (which can contain repo source) stay out of commits.
func openLog(ld string) (*os.File, string, error) {
	if err := os.MkdirAll(ld, 0o755); err != nil {
		return nil, "", err
	}
	gi := filepath.Join(ld, ".gitignore")
	if _, err := os.Stat(gi); err != nil {
		if err := os.WriteFile(gi, []byte("*\n"), 0o644); err != nil {
			return nil, "", err
		}
	}
	p := filepath.Join(ld, "init-"+time.Now().Format("20060102-150405")+".log")
	f, err := os.Create(p)
	return f, p, err
}

// codexReady reports why Codex cannot be used, or nil when it is installed
// and logged in.
func codexReady(bin string) error {
	if _, err := exec.LookPath(bin); err != nil {
		return fmt.Errorf("cannot find %q; install Codex", bin)
	}
	if err := exec.Command(bin, "login", "status").Run(); err != nil {
		return fmt.Errorf("Codex is not logged in; run `%s login`", bin)
	}
	return nil
}

// pickReviewer chooses the agent that reviews the draft, and checks it is
// usable before any drafting starts. It should be a different provider from
// the drafter: auto uses Codex when it is ready and otherwise falls back to
// the drafter's backend, with a note saying so. codex insists on Codex and
// fails if it is not ready. It returns a nil reviewer to skip the review.
func pickReviewer(name string, drafter draft.Backend, model, codexBin string, ready func(string) error) (draft.Backend, string, error) {
	switch name {
	case "none":
		return nil, "", nil
	case "same":
		return drafter, "the reviewer is the same provider as the drafter, so it may share its blind spots.", nil
	case "codex":
		if err := ready(codexBin); err != nil {
			return nil, "", fmt.Errorf("%v (or use -review-backend same)", err)
		}
		return draft.Codex{Bin: codexBin, Model: model}, "", nil
	case "auto", "":
		if err := ready(codexBin); err != nil {
			return drafter, fmt.Sprintf("%v. %s will review its own draft, so it may share its blind spots.", err, drafter.Name()), nil
		}
		return draft.Codex{Bin: codexBin, Model: model}, "", nil
	}
	return nil, "", fmt.Errorf("unknown review backend %q (use auto, codex, same or none)", name)
}

// pickBackend chooses how to reach an LLM. In auto mode an API key wins when
// ANTHROPIC_API_KEY is set; otherwise the claude command is used. The openai
// backend (OpenAI-compatible APIs) is never chosen by auto.
func pickBackend(name, apiKey, model, claudeBin string) (draft.Backend, error) {
	switch name {
	case "api":
		if apiKey == "" {
			return nil, errors.New("the api backend needs ANTHROPIC_API_KEY to be set")
		}
		return draft.API{Key: apiKey, Model: model}, nil
	case "openai":
		// Only on request: sending a repository to another provider is an explicit choice,
		// so "auto" never picks this, whatever is set in the environment.
		if model == "" {
			return nil, errors.New("the openai backend needs a model: pass -model or set DIFFORA_MODEL")
		}
		key, base := os.Getenv("OPENAI_API_KEY"), os.Getenv("OPENAI_BASE_URL")
		if key == "" && base == "" {
			return nil, errors.New("the openai backend needs OPENAI_API_KEY (or OPENAI_BASE_URL for a local server that needs no key)")
		}
		return draft.OpenAI{Key: key, Model: model, BaseURL: base}, nil
	case "claude":
		if _, err := exec.LookPath(claudeBin); err != nil {
			return nil, fmt.Errorf("cannot find %q; install Claude Code or use -backend api", claudeBin)
		}
		return draft.CLI{Bin: claudeBin}, nil
	case "auto":
		if apiKey != "" {
			return draft.API{Key: apiKey, Model: model}, nil
		}
		if _, err := exec.LookPath(claudeBin); err == nil {
			return draft.CLI{Bin: claudeBin}, nil
		}
		return nil, errors.New("no way to reach an LLM: install Claude Code (the claude command) or set ANTHROPIC_API_KEY")
	}
	return nil, fmt.Errorf("unknown backend %q (use auto, claude, api or openai)", name)
}

// ---- shared ----

func readList(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	files := []string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if t := strings.TrimSpace(sc.Text()); t != "" {
			files = append(files, t)
		}
	}
	return files, sc.Err()
}

func report(w io.Writer, name string, r stations.Result) {
	fmt.Fprintf(w, "%s: %d errors, %d warnings, %d TODO(confirm)\n", name, r.Errors(), r.Warnings(), r.TodoCount)
	shown := map[string]int{}
	hidden := map[string]int{}
	var order []string
	for _, p := range r.Problems {
		if shown[p.Code] == 0 && hidden[p.Code] == 0 {
			order = append(order, p.Code)
		}
		if shown[p.Code] >= perCodeLimit {
			hidden[p.Code]++
			continue
		}
		shown[p.Code]++
		loc := "       "
		if p.Line > 0 {
			loc = fmt.Sprintf("line %-3d", p.Line)
		}
		fmt.Fprintf(w, "%-7s %s %-20s %s\n", p.Level, loc, p.Code, p.Msg)
	}
	for _, code := range order {
		if n := hidden[code]; n > 0 {
			fmt.Fprintf(w, "        ...and %d more %s\n", n, code)
		}
	}
}

// ---- map ----

func runMap(args []string, out, errw io.Writer) int { return runMapPR(args, out, errw, nil) }

// runMapPR is runMap; pr is set when `diffora view` asks for a pull request.
func runMapPR(args []string, out, errw io.Writer, pr *match.PR) int {
	fs := flag.NewFlagSet("map", flag.ContinueOnError)
	fs.SetOutput(errw)
	f := addMatchFlags(fs)
	outFile := fs.String("out", "diffora-map.html", "where to write the page")
	open := fs.Bool("open", false, "open the page in the default browser")
	noStories := fs.Bool("no-stories", false, "do not ask an LLM to write the review route; use one stop per station")
	backend := fs.String("backend", "auto", "how to reach an LLM for the review route: auto, claude, api or openai")
	model := fs.String("model", os.Getenv("DIFFORA_MODEL"), "model for the api or openai backend (api default "+draft.DefaultModel+"; openai has none)")
	claudeBin := fs.String("claude-bin", "claude", "the claude command")
	reviewer := fs.Bool("reviewer", false, "show only the review file kept for this commit; never call an LLM")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	f.repair = func(src string, files []string, w io.Writer) (string, string, bool) {
		b, err := pickBackend(*backend, os.Getenv("ANTHROPIC_API_KEY"), *model, *claudeBin)
		if err != nil {
			fmt.Fprintf(w, "diffora: cannot fix it automatically: %v\n", err)
			return "", "", false
		}
		o, err := draft.Repair(context.Background(), b, *f.dir, src, files, 2, w, nil)
		if err != nil || o.Result.Errors() > 0 {
			return "", "", false
		}
		saved := strings.TrimSuffix(*f.file, filepath.Ext(*f.file)) + ".fixed" + filepath.Ext(*f.file)
		if os.WriteFile(filepath.Join(*f.dir, saved), []byte(o.YAML), 0o644) != nil {
			saved = "(could not be saved)"
		}
		return o.YAML, saved, true
	}
	rep, code, ok := loadReport(f, "map", errw)
	if !ok {
		return code
	}
	if pr != nil {
		rep.PR, rep.Base, rep.Head = pr, pr.Base, pr.Head
	}
	addTour(&rep, *f.dir, *f.head, *reviewer, *noStories, func() {
		addStories(&rep, *f.dir, *backend, *model, *claudeBin, errw)
	}, errw)
	html, err := page.Render(rep)
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	if err := os.WriteFile(*outFile, html, 0o644); err != nil {
		fmt.Fprintf(errw, "diffora: cannot write %s: %v\n", *outFile, err)
		return 2
	}
	fmt.Fprintf(out, "wrote %s (%d files changed, %d stations touched)\n", *outFile, rep.Total, len(rep.Lit()))
	if *open {
		if err := openFile(*outFile); err != nil {
			fmt.Fprintf(errw, "diffora: could not open the page: %v (open %s yourself)\n", err, *outFile)
		}
	}
	return 0
}

// addTour puts the review (route, summary, risks, decisions) on the page from a
// review file kept in the repo for this head commit. If the file is there, it
// wins, so the author's edits stand. If not, the author's run asks the LLM
// (generate) and saves the answer; a reviewer's run (-reviewer) shows only a
// file that is already there and never calls an LLM.
func addTour(rep *match.Report, dir, head string, reviewer, noStories bool, generate func(), errw io.Writer) {
	out, err := repo.Git(dir, "rev-parse", head)
	if err != nil {
		if !noStories && !reviewer {
			generate()
		}
		return
	}
	sha := strings.TrimSpace(string(out))
	if len(sha) > 12 {
		sha = sha[:12]
	}
	path := tour.Path(dir, sha)
	rel := filepath.ToSlash(filepath.Join(tour.Dir, sha+".yaml"))
	if _, err := os.Stat(path); err == nil {
		l, err := tour.Read(path, *rep)
		switch {
		case err != nil:
			fmt.Fprintf(errw, "diffora: note: cannot use %s (%v); showing one stop per station\n", rel, err)
		default:
			rep.Stories, rep.Review = l.Result.Stories, l.Result.Review
			rep.Tour = &match.Tour{File: rel}
			fmt.Fprintf(errw, "diffora: review: %s\n", rel)
		}
		return
	}
	if reviewer {
		if others := tour.Others(dir); len(others) > 0 {
			fmt.Fprintf(errw, "diffora: note: no review for commit %s; the reviews in %s are for other commits, so the tour is out of date. Showing one stop per station\n", sha, tour.Dir)
		} else {
			fmt.Fprintf(errw, "diffora: note: no review for commit %s; showing one stop per station\n", sha)
		}
		return
	}
	if noStories {
		return
	}
	generate()
	if len(rep.Stories) == 0 {
		return
	}
	if err := tour.Write(path, sha, rep.Base, story.Result{Stories: rep.Stories, Review: rep.Review}); err != nil {
		fmt.Fprintf(errw, "diffora: note: could not save the review file: %v\n", err)
		return
	}
	rep.Tour = &match.Tour{File: rel}
	fmt.Fprintf(errw, "diffora: wrote the review to %s. Edit it to change what the page shows\n", rel)
}

// addStories asks an LLM to group the change into a review route. Any problem
// is a note and the page falls back to one stop per station.
func addStories(rep *match.Report, dir, backend, model, claudeBin string, errw io.Writer) {
	if rep.Total == 0 || rep.Diffs == nil {
		return
	}
	b, err := pickBackend(backend, os.Getenv("ANTHROPIC_API_KEY"), model, claudeBin)
	if err != nil {
		fmt.Fprintf(errw, "diffora: note: no review route (%v); using one stop per station\n", err)
		return
	}
	c, ok := b.(draft.Completer)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	began := time.Now()
	res, cached, err := story.Generate(ctx, c, dir, *rep, nil)
	if err != nil {
		fmt.Fprintf(errw, "diffora: note: could not write the review route with %s (%v); using one stop per station\n", c.Name(), err)
		return
	}
	rep.Stories, rep.Review = res.Stories, res.Review
	if cached {
		fmt.Fprintf(errw, "diffora: review route: %d steps (from .diffora/stories)\n", len(rep.Stories))
	} else {
		fmt.Fprintf(errw, "diffora: review route: %d steps written by %s in %s\n", len(rep.Stories), c.Name(), time.Since(began).Round(time.Second))
	}
}

func openFile(path string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", path).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", path).Start()
	default:
		return exec.Command("xdg-open", path).Start()
	}
}

// ---- stats ----

func runStats(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(errw)
	dir := fs.String("C", ".", "repo directory")
	file := fs.String("file", defaultFile, "station file, relative to -C")
	asJSON := fs.Bool("json", false, "print the stats as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ev, draftYAML, err := metrics.Last(*dir)
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	path := filepath.Join(*dir, *file)
	cur, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(errw, "diffora: cannot read %s: %v\n", *file, err)
		return 2
	}
	info, err := os.Stat(path)
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	st := metrics.Build(ev, draftYAML, string(cur), info.ModTime())
	if *asJSON {
		return writeJSON(out, errw, st)
	}
	fmt.Fprint(out, st.Text())
	return 0
}

// explainProblems says, in plain words, what is wrong with a station file and
// what to do, for the errors only.
func explainProblems(file string, r stations.Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "diffora: this PR cannot be shown because %s (the file that describes the repo's map) has %s that diffora could not fix on its own:\n", file, plural(r.Errors(), "problem"))
	n := 0
	for _, p := range r.Problems {
		if p.Level != stations.Error {
			continue
		}
		if n++; n > 5 {
			fmt.Fprintf(&b, "  ...and %d more\n", r.Errors()-5)
			break
		}
		at := ""
		if p.Line > 0 {
			at = fmt.Sprintf(" (line %d)", p.Line)
		}
		fmt.Fprintf(&b, "  - %s%s\n", friendlyProblem(p), at)
	}
	fmt.Fprintf(&b, "To fix it: edit %s, or delete it and run `diffora init` to draft a new one. `diffora check` shows the technical details.\n", file)
	return b.String()
}

func friendlyProblem(p stations.Problem) string {
	switch p.Code {
	case "bad-yaml":
		return "the file is not valid YAML, so it could not be read (" + p.Msg + "). A value with a comma or colon in it usually needs double quotes"
	case "unresolved-ref":
		return "a line on the map points at a station that does not exist: " + p.Msg
	case "duplicate-id":
		return "two stations share the same id: " + p.Msg
	case "double-claimed-file":
		return "a file is claimed by two stations, and each file may belong to only one: " + p.Msg
	case "empty-station":
		return "a station owns no files because its file patterns match nothing in the repo: " + p.Msg
	case "missing-field":
		return "something required is missing: " + p.Msg
	case "conflicting-edge":
		return "the same connection is described twice with different labels: " + p.Msg
	case "self-loop":
		return "a station is connected to itself: " + p.Msg
	}
	return p.Msg
}
