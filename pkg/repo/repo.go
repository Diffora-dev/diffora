// Package repo runs the few git commands diffora needs.
package repo

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Git runs git in dir and returns its standard output.
func Git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Files lists every file at a commit, like `git ls-tree -r --name-only`.
func Files(dir, rev string) ([]string, error) {
	out, err := Git(dir, "ls-tree", "-r", "-z", "--name-only", rev)
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// Show returns the content of a file at a commit.
func Show(dir, rev, path string) ([]byte, error) {
	return Git(dir, "show", rev+":"+path)
}

// Change is one file a range of commits touched. Status is A (added),
// M (modified) or D (deleted); renames and copies are reported as a delete
// plus an add, so each side lands on its own station.
type Change struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Test   bool   `json:"test,omitempty"` // test code: set by match
}

// Changes lists the files a PR changed: the diff from the merge base of base
// and head to head, like `git diff base...head`.
func Changes(dir, base, head string) ([]Change, error) {
	out, err := Git(dir, "diff", "--name-status", "-z", "--no-renames", base+"..."+head)
	if err != nil {
		return nil, err
	}
	toks := strings.Split(string(out), "\x00")
	var changes []Change
	for i := 0; i+1 < len(toks); i += 2 {
		status := toks[i]
		if status == "" {
			continue
		}
		// T (type change) and U (unmerged) count as modified.
		switch status[0] {
		case 'A', 'D':
		default:
			status = "M"
		}
		changes = append(changes, Change{Path: toks[i+1], Status: status[:1]})
	}
	return changes, nil
}

// plainDiff makes `git diff` print the standard patch whatever the user's git config says:
// diff.external and textconv would replace it, diff.noprefix would drop the a/ b/ prefixes.
var plainDiff = []string{"--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/"}

// Range is a run of lines, both ends included, in the new version of a file.
type Range struct{ Start, End int }

var hunkRE = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@`)

// DiffLines returns, for every file a PR changed, the lines it touched in the
// new version, from `git diff base...head`. A pure deletion is reported as the
// single line just before it.
func DiffLines(dir, base, head string) (map[string][]Range, error) {
	out, err := Git(dir, append([]string{"-c", "core.quotepath=off", "diff", "-U0", "--no-renames", "--no-color"}, append(plainDiff, base+"..."+head)...)...)
	if err != nil {
		return nil, err
	}
	res := map[string][]Range{}
	cur := ""
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "+++ "):
			p := strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
			if p == "/dev/null" {
				cur = ""
			} else {
				cur = strings.TrimPrefix(p, "b/")
			}
		case strings.HasPrefix(line, "@@") && cur != "":
			m := hunkRE.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			start, _ := strconv.Atoi(m[1])
			n := 1
			if m[2] != "" {
				n, _ = strconv.Atoi(m[2])
			}
			if n == 0 {
				if start < 1 {
					start = 1
				}
				res[cur] = append(res[cur], Range{start, start})
			} else {
				res[cur] = append(res[cur], Range{start, start + n - 1})
			}
		}
	}
	return res, nil
}

// ReadFiles returns the content of many files at a commit with one git
// process. Files that do not exist at rev are left out.
func ReadFiles(dir, rev string, paths []string) (map[string][]byte, error) {
	cmd := exec.Command("git", "-C", dir, "cat-file", "--batch")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		w := bufio.NewWriter(in)
		for _, p := range paths {
			fmt.Fprintf(w, "%s:%s\n", rev, p)
		}
		w.Flush()
		in.Close()
	}()
	out := make(map[string][]byte, len(paths))
	r := bufio.NewReaderSize(stdout, 1<<20)
	for _, p := range paths {
		header, err := r.ReadString('\n')
		if err != nil {
			cmd.Wait()
			return nil, fmt.Errorf("git cat-file: %w: %s", err, strings.TrimSpace(stderr.String()))
		}
		f := strings.Fields(header)
		if strings.HasSuffix(strings.TrimSpace(header), " missing") || len(f) < 3 {
			continue
		}
		size, err := strconv.Atoi(f[len(f)-1])
		if err != nil {
			cmd.Wait()
			return nil, fmt.Errorf("git cat-file: bad header %q", strings.TrimSpace(header))
		}
		buf := make([]byte, size+1) // content plus the newline git adds
		if _, err := io.ReadFull(r, buf); err != nil {
			cmd.Wait()
			return nil, fmt.Errorf("git cat-file: %w", err)
		}
		out[p] = buf[:size]
	}
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("git cat-file: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
