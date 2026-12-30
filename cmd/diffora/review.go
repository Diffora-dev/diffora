package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Diffora-dev/diffora/internal/llm"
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
	// Unlike map, the default is not read from .diffora/config.yaml in the
	// working tree: the PR under review must not choose its own judge.
	backend := fs.String("backend", "auto", "how to reach an LLM for plain-word rules: auto, claude, api or openai")
	model := fs.String("model", os.Getenv("DIFFORA_MODEL"), "model for the api backend (default "+llm.DefaultModel+") or the openai backend (no default)")
	limit := fs.Duration("timeout", 12*time.Minute, "time limit for all of the model's answers together")
	claudeBin := fs.String("claude-bin", "claude", "the claude command")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *base == "" || fs.NArg() > 0 {
		fmt.Fprintln(errw, "diffora: usage: diffora review -base rev [-head rev] [-C dir] [-file path] [-backend auto|claude|api|openai] [-model name] [-claude-bin path] [-timeout duration]")
		return 2
	}
	res, note, err := review.Run(*dir, *base, *head, *file, *limit, func() (llm.Model, error) {
		return pickBackend(*dir, *backend, *model, *claudeBin)
	})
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
