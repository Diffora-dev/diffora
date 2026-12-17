package draft

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Codex drafts by running `codex exec` inside the repo, in a read-only
// sandbox, so it reuses the user's Codex login. It is a different provider
// from Claude, which makes it a useful independent reviewer.
type Codex struct {
	Bin   string // defaults to "codex"
	Model string // empty means Codex's own default
}

func (c Codex) Name() string { return "Codex CLI" }

func (c Codex) bin() string {
	if c.Bin == "" {
		return "codex"
	}
	return c.Bin
}

// Args are the command line arguments for one call. The prompt goes in on
// stdin ("-"), and the final message is written to outFile.
func (c Codex) Args(dir, outFile string) []string {
	args := []string{"exec", "-s", "read-only", "--skip-git-repo-check", "--ephemeral", "-C", dir, "-o", outFile}
	if c.Model != "" {
		args = append(args, "-m", c.Model)
	}
	return append(args, "-")
}

func (c Codex) Draft(ctx context.Context, req Request) (string, error) {
	f, err := os.CreateTemp("", "diffora-codex-*.txt")
	if err != nil {
		return "", err
	}
	f.Close()
	defer os.Remove(f.Name())
	args := c.Args(req.Dir, f.Name())
	cmd := exec.CommandContext(ctx, c.bin(), args...)
	cmd.Stdin = strings.NewReader(req.Prompt)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	req.Log.Printf("running in %s: %s %s", req.Dir, c.bin(), strings.Join(args, " "))
	err = runWithWaitDelay(cmd)
	if stderr.Len() > 0 {
		req.Log.Block("stderr of "+c.bin(), stderr.String())
	}
	if err != nil {
		return "", fmt.Errorf("%s failed: %w: %s", c.bin(), err, tail(stderr.String(), 500))
	}
	reply, err := os.ReadFile(f.Name())
	if err != nil || strings.TrimSpace(string(reply)) == "" {
		return "", fmt.Errorf("%s returned no final message", c.bin())
	}
	return string(reply), nil
}
