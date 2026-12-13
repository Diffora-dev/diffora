// Package ai holds every call to an AI model: drafting, prompts, the review
// story, the review route, chat and draft metrics, each in its own package.
package ai

import (
	"errors"
	"fmt"
	"os/exec"

	"github.com/Diffora-dev/diffora/internal/ai/draft"
)

// PickBackend chooses how to reach an LLM. In auto mode an API key wins when
// ANTHROPIC_API_KEY is set; otherwise the claude command is used.
func PickBackend(name, apiKey, model, claudeBin string) (draft.Backend, error) {
	switch name {
	case "api":
		if apiKey == "" {
			return nil, errors.New("the api backend needs ANTHROPIC_API_KEY to be set")
		}
		return draft.API{Key: apiKey, Model: model}, nil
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
	return nil, fmt.Errorf("unknown backend %q (use auto, claude or api)", name)
}

// CodexReady reports why Codex cannot be used, or nil when it is installed
// and logged in.
func CodexReady(bin string) error {
	if _, err := exec.LookPath(bin); err != nil {
		return fmt.Errorf("cannot find %q; install Codex", bin)
	}
	if err := exec.Command(bin, "login", "status").Run(); err != nil {
		return fmt.Errorf("Codex is not logged in; run `%s login`", bin)
	}
	return nil
}

// PickReviewer chooses the agent that reviews the draft, and checks it is
// usable before any drafting starts. It should be a different provider from
// the drafter: auto uses Codex when it is ready and otherwise falls back to
// the drafter's backend, with a note saying so. codex insists on Codex and
// fails if it is not ready. It returns a nil reviewer to skip the review.
func PickReviewer(name string, drafter draft.Backend, model, codexBin string, ready func(string) error) (draft.Backend, string, error) {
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
