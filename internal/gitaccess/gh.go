// Package gitaccess holds every call out to the GitHub CLI (gh). Git itself is
// in the repo package, PR links in prurl.
package gitaccess

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// GHRun runs the GitHub CLI in dir. A variable so tests can stand in for it.
var GHRun = func(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("gh", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var nf *exec.Error
		if errors.As(err, &nf) {
			return nil, errors.New("the GitHub CLI (gh) is not installed; install it from https://cli.github.com and run `gh auth login`")
		}
		return nil, fmt.Errorf("gh %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// GHRunIn is GHRun with a request body on stdin. A variable so tests can stand in for it.
var GHRunIn = func(stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("gh", args...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var nf *exec.Error
		if errors.As(err, &nf) {
			return nil, errors.New("the GitHub CLI (gh) is not installed; install it from https://cli.github.com and run `gh auth login`")
		}
		return nil, fmt.Errorf("gh %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
