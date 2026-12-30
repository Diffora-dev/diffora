// Package prompts holds every prompt Diffora sends to an LLM, one file each, so
// they can be read, reviewed and changed in one place without touching code.
// The code that uses a prompt adds the facts (the PR, the repo, the chat) after it.
package prompts

import _ "embed"

// StationDraft drafts .diffora/stations.yaml for a repo (`diffora init`).
//
//go:embed station-draft.md
var StationDraft string

// ReviewRoute groups a PR into review steps and writes the AI summary.
//
//go:embed review-route.md
var ReviewRoute string

// PRChat answers a reviewer's questions about one PR. It also teaches the model
// Diffora's own vocabulary: stations, zones, lines, unowned files.
//
//go:embed pr-chat.md
var PRChat string

// ReviewRule asks whether a PR breaks one plain-word station rule (`diffora review`).
//
//go:embed review-rule.md
var ReviewRule string

// SuggestRules proposes station rules for a maintainer to pick from (`diffora suggest`).
//
//go:embed suggest-rules.md
var SuggestRules string
