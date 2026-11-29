package repo

import (
	"strconv"
	"strings"
)

// LineCounts returns how many lines each text file has at rev, with one git
// process. Binary files and empty files are left out.
func LineCounts(dir, rev string) (map[string]int, error) {
	out, err := Git(dir, "grep", "-I", "-c", "", rev, "--")
	if err != nil {
		// git grep exits 1 when nothing matches: no text files, not a failure.
		if strings.Contains(err.Error(), "exit status 1") {
			return map[string]int{}, nil
		}
		return nil, err
	}
	return parseLineCounts(string(out), rev), nil
}

// parseLineCounts reads `git grep -c` output: rev:path:count, one per file. A path
// may hold colons, so the count is cut from the right and the rev from the left.
func parseLineCounts(text, rev string) map[string]int {
	counts := map[string]int{}
	prefix := rev + ":"
	for _, ln := range strings.Split(text, "\n") {
		if !strings.HasPrefix(ln, prefix) {
			continue
		}
		ln = ln[len(prefix):]
		i := strings.LastIndexByte(ln, ':')
		if i < 0 {
			continue
		}
		n, err := strconv.Atoi(ln[i+1:])
		if err != nil {
			continue
		}
		counts[ln[:i]] = n
	}
	return counts
}
