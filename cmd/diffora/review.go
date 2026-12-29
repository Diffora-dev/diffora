package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/Diffora-dev/diffora/internal/prcheck/review"
	"github.com/Diffora-dev/diffora/internal/stationfile"
)

// runReview exits 0 for pass, 1 for block, 3 for ask and 2 when it could not start.
func runReview(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("review", flag.ContinueOnError)
	fs.SetOutput(errw)
	dir := fs.String("C", ".", "repo directory")
	file := fs.String("file", stationfile.DefaultFile, "station file, relative to -C")
	base := fs.String("base", "", "the branch or commit the PR merges into (required); the rules are read from it")
	head := fs.String("head", "HEAD", "the PR's last commit")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *base == "" || fs.NArg() > 0 {
		fmt.Fprintln(errw, "diffora: usage: diffora review -base rev [-head rev] [-C dir] [-file path]")
		return 2
	}
	res, note, err := review.Run(*dir, *base, *head, *file)
	if err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	if note != "" {
		fmt.Fprintf(errw, "diffora: note: %s\n", note)
	}
	if code := writeJSON(out, errw, res); code != 0 {
		return code
	}
	return map[string]int{review.Pass: 0, review.Block: 1, review.Ask: 3}[res.Outcome]
}
