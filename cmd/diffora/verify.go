package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/Diffora-dev/diffora/internal/codeanalysis/scan"
	"github.com/Diffora-dev/diffora/internal/codeanalysis/verify"
	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/stationfile"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

var statusText = map[verify.Status]string{
	verify.Solid:    "solid      code uses something across it (a call, or a mention of an imported name)",
	verify.Package:  "solid      code imports the outside service's package",
	verify.Imported: "dashed     imported, never used",
	verify.Declared: "dashed !   declared in package.json but never imported: may be a leftover, needs cleanup",
	verify.External: "dashed     outside service, not checked yet",
	verify.Unproven: "dashed     nothing in the code backs it",
	verify.Asserted: "dashed     asserted by a person; the code can't show it",
	verify.Reversed: "red        the code uses it only the other way round",
}

// verifyScan checks the station file's lines against what a scan found in the code.
func verifyScan(res stations.Result, sc scan.Result) verify.Report {
	return verify.Run(res, verify.Inputs{Uses: sc.Uses, Imports: sc.ImportUses, Declared: sc.Declared, Outside: sc.Outside, Unclaimed: sc.Unclaimed})
}

func runVerify(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(errw)
	dir := fs.String("C", ".", "repo directory")
	file := fs.String("file", stationfile.DefaultFile, "station file, relative to -C")
	sites := fs.Int("sites", 2, "call sites to show per line")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if parsers.New == nil {
		fmt.Fprintln(errw, "diffora: this build leaves out tree-sitter (built with -tags notreesitter), so verify is unavailable")
		return 2
	}
	r, err := scan.Run(*dir, *file, parsers.New())
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	rep := verifyScan(r.Stations, r)
	if *asJSON {
		return writeJSON(out, errw, rep)
	}

	order := []verify.Status{verify.Solid, verify.Package, verify.Imported, verify.Declared, verify.External, verify.Unproven, verify.Asserted, verify.Reversed}
	fmt.Fprintf(out, "%d lines in %s\n", len(rep.Edges), *file)
	for _, s := range order {
		if n := rep.Count(s); n > 0 {
			fmt.Fprintf(out, "  %3d  %s\n", n, statusText[s])
		}
	}
	for _, s := range order {
		if rep.Count(s) == 0 {
			continue
		}
		fmt.Fprintf(out, "\n%s\n", statusText[s])
		for _, e := range rep.Edges {
			if e.Status != s {
				continue
			}
			switch s {
			case verify.Solid:
				fmt.Fprintf(out, "  %s -> %s   %s\n", e.From, e.To, plural(len(e.Calls), "use"))
				printSites(out, e.Calls, *sites)
			case verify.Package:
				note := ""
				if e.Guessed {
					note = "   (matched by name; add packages: to confirm)"
				}
				fmt.Fprintf(out, "  %s -> %s   %s%s\n", e.From, e.To, plural(len(e.Imports), "import"), note)
				printSites(out, e.Imports, *sites)
			case verify.Imported:
				fmt.Fprintf(out, "  %s -> %s   %s\n", e.From, e.To, plural(len(e.Imports), "import"))
				printSites(out, e.Imports, *sites)
			case verify.Declared:
				fmt.Fprintf(out, "  %s -> %s   %s\n", e.From, e.To, e.Manifests[0])
			case verify.Asserted:
				fmt.Fprintf(out, "  %s -> %s\n", e.From, e.To)
			case verify.Reversed:
				fmt.Fprintf(out, "  %s -> %s   %s the other way\n", e.From, e.To, plural(len(e.Reverse), "use"))
				printSites(out, e.Reverse, *sites)
			default:
				fmt.Fprintf(out, "  %s -> %s\n", e.From, e.To)
			}
		}
	}
	var proven []verify.Edge
	for _, e := range rep.Edges {
		if e.NowProven {
			proven = append(proven, e)
		}
	}
	if len(proven) > 0 {
		fmt.Fprintf(out, "\n%d lines are marked prov: asserted, but the code now backs them, so the mark can go:\n", len(proven))
		for _, e := range proven {
			fmt.Fprintf(out, "  %s -> %s\n", e.From, e.To)
		}
	}
	if len(rep.Missing) > 0 {
		fmt.Fprintf(out, "\nMissing: %d station pairs the code connects that the file does not list\n", len(rep.Missing))
		for _, m := range rep.Missing {
			note := ""
			if m.Reverse {
				note = "   (the file lists the opposite direction)"
			}
			what := plural(len(m.Calls), "use")
			if m.Package {
				what = plural(len(m.Calls), "import") + " of its package"
			}
			fmt.Fprintf(out, "  %s -> %s   %s%s\n", m.From, m.To, what, note)
			printSites(out, m.Calls, *sites)
		}
	}
	if len(rep.Unclaimed) > 0 {
		fmt.Fprintf(out, "\nOutside packages that no outside station claims (%d). Add the ones that stand for a service to that station's packages:\n", len(rep.Unclaimed))
		for i, u := range rep.Unclaimed {
			if i == 25 {
				fmt.Fprintf(out, "  ... and %d more\n", len(rep.Unclaimed)-i)
				break
			}
			fmt.Fprintf(out, "  %-40s %s\n", u.Name, plural(u.Files, "file"))
		}
	}
	return 0
}

func printSites(out io.Writer, ss []symbols.Site, n int) {
	for i, s := range ss {
		if i == n {
			fmt.Fprintf(out, "      ... and %d more\n", len(ss)-i)
			return
		}
		tag := ""
		if s.Ref {
			tag = "  (mention)"
		}
		fmt.Fprintf(out, "      %s:%d  %s%s\n", s.File, s.Line, oneLine(s.Callee), tag)
	}
}

func oneLine(s string) string {
	for i, r := range s {
		if r == '\n' || i > 60 {
			return s[:i] + "..."
		}
	}
	return s
}
