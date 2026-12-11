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
