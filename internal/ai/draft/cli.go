package draft

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	allowedTools    = "Read,Glob,Grep,Bash(git ls-files:*),Bash(git log:*),Bash(git show:*)"
	availableTools  = "Read,Glob,Grep,Bash"
	disallowedTools = "Write,Edit,NotebookEdit,WebFetch,WebSearch"
)

// CLI drafts by running the `claude` command in print mode inside the repo,
// so it reuses the user's existing Claude Code login.
type CLI struct {
	Bin string // defaults to "claude"
}

func (c CLI) Name() string { return "claude CLI" }

func (c CLI) bin() string {
	if c.Bin == "" {
		return "claude"
	}
	return c.Bin
}

// Args are the command line arguments for one call.
func (c CLI) Args(prompt string) []string {
	return []string{"-p", prompt, "--tools", availableTools, "--allowedTools", allowedTools, "--disallowedTools", disallowedTools}
}

func (c CLI) Draft(ctx context.Context, req Request) (string, error) {
	args := c.Args(req.Prompt)
	cmd := exec.CommandContext(ctx, c.bin(), args...)
	cmd.Dir = req.Dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	shown := append([]string(nil), args...)
	shown[1] = "<prompt>"
	req.Log.Printf("running in %s: %s %s", req.Dir, c.bin(), strings.Join(shown, " "))
	err := runWithWaitDelay(cmd)
	if stderr.Len() > 0 {
		req.Log.Block("stderr of "+c.bin(), stderr.String())
	}
	if err != nil {
		return "", fmt.Errorf("%s failed: %w: %s", c.bin(), err, tail(stderr.String(), 500))
	}
	return stdout.String(), nil
}

func runWithWaitDelay(cmd *exec.Cmd) error {
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return err
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "..." + s[len(s)-n:]
	}
	return s
}

// Complete runs `claude -p` with no tools, the prompt on stdin, and returns its
// reply. Stdin because Linux caps one argument at 128 KiB.
func (c CLI) Complete(ctx context.Context, prompt string, lg *Log) (string, error) {
	dir, err := os.MkdirTemp("", "diffora-claude-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, c.bin(), "-p", "--tools", "", "--strict-mcp-config")
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	lg.Printf("running %s -p < <prompt> (%d bytes)", c.bin(), len(prompt))
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s failed: %w: %s", c.bin(), err, tail(stderr.String(), 500))
	}
	return stdout.String(), nil
}

func (c CLI) ModelName() string { return "claude CLI" }
