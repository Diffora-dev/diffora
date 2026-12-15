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
	Tip     string         `json:"tip"` // the base branch commit checked against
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
	c := Conflicts{Tip: strings.TrimSpace(string(tip))}
	// The plain conflict style keeps the markers parseConflictHunks expects,
	// whatever the user's merge.conflictStyle says.
	cmd := exec.Command("git", "-C", dir, "-c", "core.quotepath=off", "-c", "merge.conflictStyle=merge",
		"merge-tree", "--write-tree", "--name-only", "-z", head, c.Tip)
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
	tree, files, err := parseMergeTree(string(out))
	if err != nil {
		return Conflicts{Tip: c.Tip}, err
	}
	c.Files = files
	var withLines []string
	for _, f := range files {
		if f.Kind == "contents" || f.Kind == "add/add" {
			withLines = append(withLines, f.Path)
		}
	}
	blobs, err := ReadFiles(dir, tree, withLines)
	if err != nil {
		return c, fmt.Errorf("could not read the conflicting lines: %w", err)
	}
	for i := range c.Files {
		if b, ok := blobs[c.Files[i].Path]; ok {
			c.Files[i].Hunks = parseConflictHunks(string(b))
		}
	}
	return c, nil
}

// parseMergeTree reads `git merge-tree --write-tree --name-only -z` output: the
// tree NUL, conflicted paths each NUL, an empty field, then messages as
// <count> NUL <paths...> NUL <type> NUL <text> NUL.
func parseMergeTree(out string) (string, []ConflictFile, error) {
	f := strings.Split(out, "\x00")
	tree, i := f[0], 1
	var paths []string
	for ; i < len(f) && f[i] != ""; i++ {
		paths = append(paths, f[i])
	}
	kinds := map[string]string{}
	for i++; i < len(f) && f[i] != ""; {
		n, err := strconv.Atoi(f[i])
		if err != nil || i+n+2 >= len(f) {
			return "", nil, fmt.Errorf("git merge-tree: cannot read its message at field %d", i)
		}
		if k, ok := strings.CutPrefix(f[i+1+n], "CONFLICT ("); ok {
			for _, p := range f[i+1 : i+1+n] {
				if kinds[p] == "" { // binary files also get a "contents" message after "binary"
					kinds[p] = strings.TrimSuffix(k, ")")
				}
			}
		}
		i += n + 3
	}
	files := make([]ConflictFile, len(paths))
	for j, p := range paths {
		if kinds[p] == "" {
			return "", nil, fmt.Errorf("git merge-tree: no conflict type for %s", p)
		}
		files[j] = ConflictFile{Path: p, Kind: kinds[p]}
	}
	return tree, files, nil
}

func parseConflictHunks(text string) []ConflictHunk {
	var hunks []ConflictHunk
	var cur *ConflictHunk
	inTheirs := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch {
		case cur == nil && strings.HasPrefix(line, "<<<<<<<"):
			cur, inTheirs = &ConflictHunk{Ours: []string{}, Theirs: []string{}}, false
		case cur == nil:
		// shortcut: a PR line that is exactly "=======" ends its side early, upgrade if a real PR shows it.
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
