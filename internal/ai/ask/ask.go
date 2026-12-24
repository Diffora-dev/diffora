// Package ask answers a reviewer's questions about one pull request. It puts
// the PR's facts (changed files, diffs, the AI summary) and the conversation so
// far into one prompt and sends it to an LLM.
package ask

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/Diffora-dev/diffora/internal/ai/prompts"
	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
	"github.com/Diffora-dev/diffora/internal/route"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

const (
	maxTurns   = 20   // messages of history kept: the newest ones
	maxMessage = 2000 // bytes of one message
	maxReply   = 4000
)

// Message is one turn of the conversation.
type Message struct {
	Role    string `json:"role"` // "user" or "bot"
	Content string `json:"content"`
}

// Clean keeps the newest turns, drops empty ones and anything that is not a
// user or bot message, and cuts long ones. The last message must be the user's.
func Clean(msgs []Message) ([]Message, error) {
	var out []Message
	for _, m := range msgs {
		c := strings.TrimSpace(m.Content)
		if c == "" || (m.Role != "user" && m.Role != "bot") {
			continue
		}
		if len(c) > maxMessage {
			c = c[:maxMessage]
		}
		out = append(out, Message{m.Role, c})
	}
	if len(out) > maxTurns {
		out = out[len(out)-maxTurns:]
	}
	if len(out) == 0 || out[len(out)-1].Role != "user" {
		return nil, errors.New("ask a question first")
	}
	return out, nil
}

// Input is what one answer is built from.
type Input struct {
	Report   match.Report
	Stations *stations.Result // the repo's station file at the PR's head; nil when it could not be read
	Messages []Message
}

// BuildPrompt is the whole request for one answer.
func BuildPrompt(in Input) string {
	rep, msgs := in.Report, in.Messages
	var b strings.Builder
	b.WriteString(prompts.PRChat)
	b.WriteString("\n--- PR facts ---\n")
	if rep.PR != nil {
		fmt.Fprintf(&b, "PR #%d: %s (%s <- %s)\n", rep.PR.Number, rep.PR.Title, rep.PR.Base, rep.PR.Head)
	}
	if rv := rep.Review; rv != nil {
		if rv.Summary != "" {
			b.WriteString("Summary: " + rv.Summary + "\n")
		}
		for _, r := range rv.Risks {
			fmt.Fprintf(&b, "Risk (%s): %s. %s\n", r.At, r.Title, r.Text)
		}
		for _, d := range rv.Decisions {
			fmt.Fprintf(&b, "Open decision (%s): %s %s\n", d.At, d.Question, d.Context)
		}
		if rec := rv.Recommendation; rec != nil {
			fmt.Fprintf(&b, "Recommendation: %s. %s\n", rec.Verdict, rec.Reason)
		}
	}
	b.WriteString("\n" + stationMap(in))
	b.WriteString("\n" + route.Context(rep))
	b.WriteString("\n--- Conversation ---\n")
	for _, m := range msgs {
		who := "Reviewer"
		if m.Role == "bot" {
			who = "Diffora AI"
		}
		fmt.Fprintf(&b, "%s: %s\n", who, m.Content)
	}
	b.WriteString("Diffora AI:")
	return b.String()
}

// Answer returns the reply to the last user message.
func Answer(ctx context.Context, c llm.Model, in Input, lg *llm.Log) (string, error) {
	msgs, err := Clean(in.Messages)
	if err != nil {
		return "", err
	}
	in.Messages = msgs
	reply, err := c.Complete(ctx, llm.Request{Prompt: BuildPrompt(in), Log: lg})
	if err != nil {
		return "", err
	}
	reply = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(reply), "Diffora AI:"))
	if len(reply) > maxReply {
		reply = reply[:maxReply] + "…"
	}
	if reply == "" {
		return "", errors.New("the model sent no answer")
	}
	return reply, nil
}

const maxGlobs = 12 // globs shown for one station

// stationMap tells the model what Diffora knows about the repo's structure:
// every station with the globs it claims and its group, the lines between
// stations, what is hidden, and, for each unowned changed file, the stations
// that own files in the same folder.
func stationMap(in Input) string {
	rep := in.Report
	var b strings.Builder
	b.WriteString("--- Station map ---\n")
	if r := in.Stations; r != nil {
		fmt.Fprintf(&b, "Station file: %d stations, %d lines. Each station: id | name | zone | claims | what this PR changed in it.\n", len(r.Stations), len(r.Edges))
		changed := map[string][]string{}
		for _, s := range rep.Stations {
			for _, c := range s.Changes {
				changed[s.ID] = append(changed[s.ID], c.Path)
			}
		}
		for _, s := range r.Stations {
			claims := "owns no files (outside service)"
			if !s.Outside {
				g := s.Files
				more := ""
				if len(g) > maxGlobs {
					g, more = g[:maxGlobs], fmt.Sprintf(" (+%d more)", len(s.Files)-maxGlobs)
				}
				claims = "claims " + strings.Join(g, ", ") + more
			}
			if len(s.Packages) > 0 {
				claims += "; packages " + strings.Join(s.Packages, ", ")
			}
			zone := s.Group
			if zone == "" {
				zone = "no zone"
			}
			fmt.Fprintf(&b, "- %s | %s | %s | %s | changed: %d\n", s.ID, s.Name, zone, claims, len(changed[s.ID]))
		}
		names := map[string]string{}
		for _, s := range r.Stations {
			names[s.ID] = s.Name
		}
		for _, e := range r.Edges {
			l := ""
			if e.Label != "" {
				l = " (" + e.Label + ")"
			}
			fmt.Fprintf(&b, "line: %s -> %s%s\n", names[e.From], names[e.To], l)
		}
		if len(r.Hide) > 0 {
			b.WriteString("hidden (not drawn): " + strings.Join(r.Hide, ", ") + "\n")
		}
	} else {
		b.WriteString("The station file could not be read, so station globs are unknown. Station names and the files each owns are below.\n")
		for _, s := range rep.Stations {
			fmt.Fprintf(&b, "- %s (%s)%s\n", s.Name, orNone(s.Group), map[bool]string{true: ", outside service"}[s.Outside])
		}
	}
	if len(rep.Unowned) > 0 {
		b.WriteString("\nUnowned changed files (no station claims them), with the stations that own files in the same folder:\n")
		for _, u := range rep.Unowned {
			near := nearStations(rep, path.Dir(u.Path))
			if len(near) == 0 {
				near = []string{"none: the folder is new to every station"}
			}
			fmt.Fprintf(&b, "- %s: %s\n", u.Path, strings.Join(near, "; "))
		}
	}
	if len(rep.Ambiguous) > 0 {
		b.WriteString("\nClaimed by more than one station:\n")
		for _, a := range rep.Ambiguous {
			fmt.Fprintf(&b, "- %s: %s\n", a.Change.Path, strings.Join(a.Stations, ", "))
		}
	}
	return b.String()
}

func orNone(s string) string {
	if s == "" {
		return "no zone"
	}
	return s
}

// nearStations names the stations that own a file in dir, or failing that in
// the closest parent folder where one does.
func nearStations(rep match.Report, dir string) []string {
	for ; ; dir = path.Dir(dir) {
		seen := map[string]bool{}
		for _, s := range rep.Stations {
			if s.Outside {
				continue
			}
			for _, p := range owned(s) {
				if path.Dir(p) == dir {
					seen[s.Name] = true
				}
			}
		}
		if len(seen) > 0 {
			var out []string
			for n := range seen {
				out = append(out, n+" (owns files in "+dir+"/)")
			}
			sort.Strings(out)
			return out
		}
		if dir == "." || dir == "/" || dir == "" {
			return nil
		}
	}
}

func owned(s match.Station) []string {
	var out []string
	for _, c := range s.Changes {
		out = append(out, c.Path)
	}
	return append(out, s.Unchanged...)
}
