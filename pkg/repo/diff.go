package repo

import (
	"regexp"
	"strconv"
	"strings"
)

var hunkFullRE = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

// DiffLine is one line of a file's diff. K is "add", "del" or "ctx"; Old and New
// are its line numbers in the base and head versions (0 where it has none).
type DiffLine struct {
	K   string `json:"k"`
	S   string `json:"s"`
	Old int    `json:"o,omitempty"`
	New int    `json:"n,omitempty"`
}

// Hunk is one stretch of changes with its surrounding lines.
type Hunk struct {
	Head  string     `json:"head"` // the @@ line
	Lines []DiffLine `json:"lines"`
}

// FileDiff is the diff of one file. Hunks is empty for a binary file. Truncated
// is set when lines past MaxDiffLines were left out.
type FileDiff struct {
	Add       int    `json:"add"`
	Del       int    `json:"del"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Hunks     []Hunk `json:"hunks"`
}

// MaxDiffLines is how many diff lines are kept for one file. A generated file or a
// lock file would otherwise make the page huge.
const MaxDiffLines = 1500

// DiffText returns the diff of every changed file with three lines of context,
// like `git diff base...head`.
func DiffText(dir, base, head string) (map[string]FileDiff, error) {
	out, err := Git(dir, append([]string{"-c", "core.quotepath=off", "diff", "-U3", "--no-renames", "--no-color"}, append(plainDiff, base+"..."+head)...)...)
	if err != nil {
		return nil, err
	}
	return parseDiff(string(out)), nil
}

func parseDiff(text string) map[string]FileDiff {
	res := map[string]FileDiff{}
	var cur string
	var fd FileDiff
	var hunk *Hunk
	kept := 0
	oldNo, newNo := 0, 0
	flush := func() {
		if hunk != nil {
			fd.Hunks = append(fd.Hunks, *hunk)
			hunk = nil
		}
		if cur != "" {
			if fd.Hunks == nil {
				fd.Hunks = []Hunk{}
			}
			res[cur] = fd
		}
		cur, fd, kept = "", FileDiff{}, 0
	}
	inHeader := false
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			flush()
			inHeader = true
		case inHeader && strings.HasPrefix(line, "--- "):
			if p := strings.TrimSpace(strings.TrimPrefix(line, "--- ")); p != "/dev/null" {
				cur = strings.TrimPrefix(p, "a/")
			}
		case inHeader && strings.HasPrefix(line, "+++ "):
			if p := strings.TrimSpace(strings.TrimPrefix(line, "+++ ")); p != "/dev/null" {
				cur = strings.TrimPrefix(p, "b/")
			}
		case inHeader && strings.HasPrefix(line, "Binary files "):
			// "Binary files a/x and b/x differ": no ---/+++ lines follow
			f := strings.TrimSuffix(strings.TrimPrefix(line, "Binary files "), " differ")
			if i := strings.LastIndex(f, " and "); i >= 0 {
				p := strings.TrimPrefix(f[i+5:], "b/")
				if p == "/dev/null" {
					p = strings.TrimPrefix(f[:i], "a/")
				}
				cur = p
			}
			fd.Binary = true
		case strings.HasPrefix(line, "@@"):
			inHeader = false
			if hunk != nil {
				fd.Hunks = append(fd.Hunks, *hunk)
			}
			hunk = &Hunk{Head: line}
			m := hunkFullRE.FindStringSubmatch(line)
			if m != nil {
				oldNo, _ = strconv.Atoi(m[1])
				newNo, _ = strconv.Atoi(m[2])
			}
		case hunk != nil && !inHeader && len(line) > 0 && (line[0] == '+' || line[0] == '-' || line[0] == ' '):
			var dl DiffLine
			switch line[0] {
			case '+':
				dl = DiffLine{K: "add", S: line[1:], New: newNo}
				newNo++
				fd.Add++
			case '-':
				dl = DiffLine{K: "del", S: line[1:], Old: oldNo}
				oldNo++
				fd.Del++
			default:
				dl = DiffLine{K: "ctx", S: line[1:], Old: oldNo, New: newNo}
				oldNo++
				newNo++
			}
			if kept >= MaxDiffLines {
				fd.Truncated = true
				continue
			}
			kept++
			hunk.Lines = append(hunk.Lines, dl)
		}
	}
	flush()
	return res
}
