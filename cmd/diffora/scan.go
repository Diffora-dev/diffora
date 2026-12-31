package main

import (
	"flag"
	"fmt"
	"io"
	"sort"

	"github.com/Diffora-dev/diffora/internal/codeanalysis/scan"
	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/stationfile"
)

func runScan(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(errw)
	dir := fs.String("C", ".", "repo directory")
	file := fs.String("file", stationfile.DefaultFile, "station file, relative to -C")
	sites := fs.Int("sites", 3, "call sites to show per station pair")
	unresolved := fs.Bool("unresolved", false, "list imports that point into the repo but match no file")
	from := fs.String("from", "", "trace the calls in this file (repo-relative); use with -name")
	name := fs.String("name", "", "with -from: only calls to this symbol")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if parsers.New == nil {
		fmt.Fprintln(errw, "diffora: this build leaves out tree-sitter (built with -tags notreesitter), so scan is unavailable")
		return 2
	}
	r, err := scan.Run(*dir, *file, parsers.New())
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	if *from != "" {
		return traceFile(out, errw, r, *from, *name)
	}

	fmt.Fprintf(out, "Read %d source files in %s", r.Files, r.Elapsed.Round(10*1e6))
	if r.WithErrors > 0 {
		fmt.Fprintf(out, " (%d had grammar errors, so calls in the broken parts may be missed)", r.WithErrors)
	}
	fmt.Fprintln(out)
	total := r.Imports[symbols.Internal] + r.Imports[symbols.External] + r.Imports[symbols.Unresolved]
	fmt.Fprintf(out, "Imports: %d: %d in this repo, %d from outside packages, %d unresolved\n",
		total, r.Imports[symbols.Internal], r.Imports[symbols.External], r.Imports[symbols.Unresolved])

	listed := map[string]bool{}
	for _, e := range r.Stations.Edges {
		listed[e.From+">"+e.To] = true
	}
	calls := 0
	for _, u := range r.Uses {
		calls += len(u.Sites)
	}
	fmt.Fprintf(out, "Uses (calls and mentions of imported names) from one station into another (test files excluded): %d across %d station pairs\n\n", calls, len(r.Uses))

	uses := append([]symbols.Use(nil), r.Uses...)
	sort.SliceStable(uses, func(i, j int) bool {
		if len(uses[i].Sites) != len(uses[j].Sites) {
			return len(uses[i].Sites) > len(uses[j].Sites)
		}
		return uses[i].From+uses[i].To < uses[j].From+uses[j].To
	})
	notListed := 0
	for _, u := range uses {
		tag := "listed in the station file"
		if !listed[u.From+">"+u.To] {
			tag = "NOT LISTED in the station file"
			notListed++
		}
		fmt.Fprintf(out, "  %s -> %s   %s   %s\n", u.From, u.To, plural(len(u.Sites), "use"), tag)
		for i, s := range u.Sites {
			if i == *sites {
				fmt.Fprintf(out, "      ... and %d more\n", len(u.Sites)-i)
				break
			}
			fmt.Fprintf(out, "      %s:%d  %s  ->  %s\n", s.File, s.Line, s.Callee, s.To)
		}
	}
	if len(uses) > 0 {
		fmt.Fprintf(out, "\n%d of %d station pairs found in code are not in the station file.\n", notListed, len(uses))
	}
	found := map[string]bool{}
	for _, u := range uses {
		found[u.From+">"+u.To] = true
	}
	var quiet []string
	for _, e := range r.Stations.Edges {
		if !found[e.From+">"+e.To] {
			quiet = append(quiet, e.From+" -> "+e.To)
		}
	}
	if len(quiet) > 0 {
		fmt.Fprintf(out, "\n%d edges in the station file have no call in code (they may be HTTP, queue or config links, or wrong):\n", len(quiet))
		for _, q := range quiet {
			fmt.Fprintf(out, "  %s\n", q)
		}
	}
	if *unresolved && len(r.Unresolved) > 0 {
		fmt.Fprintf(out, "\nUnresolved imports (%d):\n", len(r.Unresolved))
		for i, u := range r.Unresolved {
			if i == 40 {
				fmt.Fprintf(out, "  ... and %d more\n", len(r.Unresolved)-i)
				break
			}
			fmt.Fprintf(out, "  %s:%d  %s\n", u.File, u.Line, u.Module)
		}
	}
	return 0
}

func traceFile(out, errw io.Writer, r scan.Result, from, name string) int {
	if _, ok := r.Index.File(from); !ok {
		fmt.Fprintf(errw, "diffora: %s was not read (not a tracked TypeScript, JavaScript (ES modules), Python, Java or Go file?)\n", from)
		return 2
	}
	n := 0
	for _, c := range r.Index.ResolveCalls(from) {
		if name != "" && c.Symbol != name && c.Call.Name != name {
			continue
		}
		n++
		in := ""
		if c.Call.In != "" {
			in = ", inside " + c.Call.In
		}
		fmt.Fprintf(out, "%s:%d  %s%s\n", from, c.Call.Line, c.Call.Callee, in)
		fmt.Fprintf(out, "    imported from %s (%s)\n", c.Module, c.Kind)
		switch {
		case c.Found:
			fmt.Fprintf(out, "    defined in %s:%d-%d as %s", c.To, c.Def.StartLine, c.Def.EndLine, c.Def.Name)
			if st := r.Index.Owner(c.To); st != "" {
				fmt.Fprintf(out, " (station %s)", st)
			}
			fmt.Fprintln(out)
		case c.Kind == symbols.Internal:
			fmt.Fprintf(out, "    %s was not found in that module\n", c.Symbol)
		}
	}
	if n == 0 {
		target := ""
		if name != "" {
			target = " to " + name
		}
		fmt.Fprintf(out, "no calls through imports%s in %s\n", target, from)
	}
	return 0
}
