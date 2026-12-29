package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/prcheck/review"
	"github.com/Diffora-dev/diffora/internal/stationfile"
)

// runSuggest prints rules a maintainer may paste into the station file. It
// exits 0 when it could say, 1 when it could not and 2 on bad usage.
func runSuggest(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("suggest", flag.ContinueOnError)
	fs.SetOutput(errw)
	dir := fs.String("C", ".", "repo directory")
	file := fs.String("file", stationfile.DefaultFile, "station file, relative to -C")
	rev := fs.String("rev", "HEAD", "commit whose station file and code are read")
	findings := fs.String("findings", "", "a text file of past review findings, used as evidence")
	backend := fs.String("backend", "auto", "how to reach an LLM: auto, claude, api or openai")
	model := fs.String("model", os.Getenv("DIFFORA_MODEL"), "model for the api backend (default "+llm.DefaultModel+") or the openai backend (no default)")
	claudeBin := fs.String("claude-bin", "claude", "the claude command")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(errw, "diffora: usage: diffora suggest [-C dir] [-file path] [-rev rev] [-findings file] [-backend auto|claude|api|openai] [-model name] [-claude-bin path]")
		return 2
	}
	var past []byte
	if *findings != "" {
		var err error
		if past, err = os.ReadFile(*findings); err != nil {
			fmt.Fprintf(errw, "diffora: cannot read the findings: %v\n", err)
			return 2
		}
	}
	text, dropped, err := review.Suggest(*dir, *rev, *file, string(past), func() (llm.Model, error) {
		return pickBackend(*dir, *backend, *model, *claudeBin)
	})
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 1
	}
	for _, d := range dropped {
		fmt.Fprintf(errw, "diffora: note: %s\n", d)
	}
	fmt.Fprint(out, text)
	return 0
}
