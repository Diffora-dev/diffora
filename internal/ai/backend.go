package ai

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/Diffora-dev/diffora/internal/llm"
)

// PickBackend chooses how to reach an LLM. In auto mode an API key wins when
// ANTHROPIC_API_KEY is set; otherwise the claude command is used. auto never
// picks openai, so an OPENAI_API_KEY set for another tool changes nothing.
func PickBackend(name, apiKey, model, claudeBin string) (llm.Model, error) {
	switch name {
	case "api":
		if apiKey == "" {
			return nil, errors.New("the api backend needs ANTHROPIC_API_KEY to be set")
		}
		return llm.API{Key: apiKey, Model: model}, nil
	case "openai":
		return openAI(model)
	case "claude":
		if _, err := exec.LookPath(claudeBin); err != nil {
			return nil, fmt.Errorf("cannot find %q; install Claude Code or use -backend api", claudeBin)
		}
		return llm.CLI{Bin: claudeBin}, nil
	case "auto":
		if apiKey != "" {
			return llm.API{Key: apiKey, Model: model}, nil
		}
		if _, err := exec.LookPath(claudeBin); err == nil {
			return llm.CLI{Bin: claudeBin}, nil
		}
		return nil, errors.New("no way to reach an LLM: install Claude Code (the claude command) or set ANTHROPIC_API_KEY, or use -backend openai")
	}
	return nil, fmt.Errorf("unknown backend %q (use auto, claude, api or openai)", name)
}

// openAI sets up the openai backend from the environment. The key and base URL
// are never read from .diffora/config.yaml: that file belongs to the repo, and a
// repo must not be able to send the user's key or prompts to a server it chose.
func openAI(model string) (llm.Model, error) {
	if model == "" {
		model = os.Getenv("DIFFORA_MODEL") // view and serve do not read it into -model
	}
	m := llm.OpenAI{Key: os.Getenv("OPENAI_API_KEY"), Model: model, BaseURL: os.Getenv("OPENAI_BASE_URL")}
	if m.Key == "" && m.BaseURL == "" {
		return nil, errors.New("the openai backend needs OPENAI_API_KEY to be set, or OPENAI_BASE_URL for a server that needs no key")
	}
	if err := m.Check(); err != nil {
		return nil, fmt.Errorf("bad OPENAI_BASE_URL: %w", err)
	}
	if m.Model == "" {
		return nil, errors.New("the openai backend needs a model: use -model or set DIFFORA_MODEL (llm.model in .diffora/config.yaml is read only without -backend)")
	}
	return m, nil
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
func PickReviewer(name string, drafter llm.Model, model, codexBin string, ready func(string) error) (llm.Model, string, error) {
	switch name {
	case "none":
		return nil, "", nil
	case "same":
		return drafter, "the reviewer is the same provider as the drafter, so it may share its blind spots.", nil
	case "codex":
		if err := ready(codexBin); err != nil {
			return nil, "", fmt.Errorf("%v (or use -review-backend same)", err)
		}
		return llm.Codex{Bin: codexBin, Model: model}, "", nil
	case "auto", "":
		if err := ready(codexBin); err != nil {
			return drafter, fmt.Sprintf("%v. %s will review its own draft, so it may share its blind spots.", err, drafter.Name()), nil
		}
		return llm.Codex{Bin: codexBin, Model: model}, "", nil
	}
	return nil, "", fmt.Errorf("unknown review backend %q (use auto, codex, same or none)", name)
}
