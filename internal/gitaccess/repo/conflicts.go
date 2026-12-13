package repo

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Conflicts is what merging a PR into the latest base branch would leave for
// a person to resolve. Checked is false when the check could not run, which
// is not the same as no conflicts.
type Conflicts struct {
	Base    string         `json:"base"` // the base commit checked against
	Checked bool           `json:"checked"`
	Files   []ConflictFile `json:"files,omitempty"`
}

// ConflictFile is one file git cannot merge on its own. Kind is git's conflict
// type: "contents", "binary", "modify/delete", "rename/delete", "add/add", ...
type ConflictFile struct {
	Path  string         `json:"path"`
	Kind  string         `json:"kind"`
	Hunks []ConflictHunk `json:"hunks,omitempty"` // contents and add/add only
}

// ConflictHunk is one stretch both sides changed: Ours is the PR's lines,
// Theirs the base branch's.
type ConflictHunk struct {
	Ours   []string `json:"ours"`
	Theirs []string `json:"theirs"`
}

// FindConflicts merges head into the tip of base in memory, the way GitHub
// does, with `git merge-tree --write-tree` (git 2.38 or later).
func FindConflicts(dir, base, head string) (Conflicts, error) {
	tip, err := Git(dir, "rev-parse", "--verify", base+"^{commit}")
	if err != nil {
		return Conflicts{}, err
	}
	c := Conflicts{Base: strings.TrimSpace(string(tip))}
	// The plain conflict style keeps the markers parseConflictHunks expects,
	// whatever the user's merge.conflictStyle says.
	cmd := exec.Command("git", "-C", dir, "-c", "core.quotepath=off", "-c", "merge.conflictStyle=merge",
		"merge-tree", "--write-tree", "--name-only", "-z", head, c.Base)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) { // 1 means conflicts
		return c, fmt.Errorf("git merge-tree: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	c.Checked = true
	if err == nil {
		return c, nil
	}
	// Output: tree NUL, conflicted paths each NUL, an empty field, then messages
	// as <count> NUL <paths...> NUL <type> NUL <text> NUL.
	f := strings.Split(string(out), "\x00")
	tree, i := f[0], 1
	var paths []string
	for ; i < len(f) && f[i] != ""; i++ {
		paths = append(paths, f[i])
	}
	kinds := map[string]string{}
	for i++; i < len(f); {
		n, err := strconv.Atoi(f[i])
		if err != nil || i+n+2 >= len(f) {
			break
		}
		typ := f[i+1+n]
		if k, ok := strings.CutPrefix(typ, "CONFLICT ("); ok {
			for _, p := range f[i+1 : i+1+n] {
				if kinds[p] == "" { // binary files also get a "contents" message after "binary"
					kinds[p] = strings.TrimSuffix(k, ")")
				}
			}
		}
		i += n + 3
	}
	var withLines []string
	for _, p := range paths {
		k := kinds[p]
		if k == "contents" || k == "add/add" {
			withLines = append(withLines, p)
		}
		c.Files = append(c.Files, ConflictFile{Path: p, Kind: k})
	}
	blobs, err := ReadFiles(dir, tree, withLines)
	if err != nil {
		return Conflicts{Base: c.Base}, err
	}
	for i := range c.Files {
		if b, ok := blobs[c.Files[i].Path]; ok {
			c.Files[i].Hunks = parseConflictHunks(string(b))
		}
	}
	return c, nil
}

// parseConflictHunks reads the <<<<<<< / ======= / >>>>>>> blocks git wrote.
func parseConflictHunks(text string) []ConflictHunk {
	var hunks []ConflictHunk
	var cur *ConflictHunk
	inTheirs := false
	for _, line := range strings.Split(text, "\n") {
		switch {
		case cur == nil && strings.HasPrefix(line, "<<<<<<<"):
			cur, inTheirs = &ConflictHunk{Ours: []string{}, Theirs: []string{}}, false
		case cur == nil:
		case line == "=======" && !inTheirs:
			inTheirs = true
		case inTheirs && strings.HasPrefix(line, ">>>>>>>"):
			hunks = append(hunks, *cur)
			cur = nil
		case inTheirs:
			cur.Theirs = append(cur.Theirs, line)
		default:
			cur.Ours = append(cur.Ours, line)
		}
	}
	return hunks
}
