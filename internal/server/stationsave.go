package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/server/stationedit"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// diffLine is one line of the preview the page shows before an edit is saved.
type diffLine struct {
	Op   string `json:"op"` // "+", "-" or " " (context)
	Text string `json:"text"`
}

// stationSave is what an edit to the station file did, or would do on a dry run.
type stationSave struct {
	File     string     `json:"file"`
	Diff     []diffLine `json:"diff"`
	Warnings []string   `json:"warnings,omitempty"`
	// Tracked is true when git tracks the station file in the clone. When it
	// does not, the edit stays on this machine: nothing is committed or pushed.
	Tracked bool `json:"tracked"`
	old     string
}

// editStationFile applies the page's edits to the station file in dir, in place
// (comments and columns stay). The result must pass the station checker, or
// nothing is written. With dry set it only says what would change. A PR that
// ships its own station file at head is not edited here: the file in the PR is
// the author's to change in the PR.
func editStationFile(dir, head, file string, body io.Reader, dry bool) (stationSave, error) {
	var in struct {
		Ops stationedit.Ops `json:"ops"`
	}
	if err := json.NewDecoder(body).Decode(&in); err != nil {
		return stationSave{}, fmt.Errorf("could not read the edit: %w", err)
	}
	if in.Ops.Empty() {
		return stationSave{}, errors.New("there is nothing to change")
	}
	if _, err := repo.Show(dir, head, file); err == nil {
		return stationSave{}, errors.New("this pull request has its own station file; change it in the pull request")
	}
	path := filepath.Join(dir, file)
	old, err := os.ReadFile(path)
	if err != nil {
		return stationSave{}, errors.New("the station file is not available to save into")
	}
	text, err := stationedit.Apply(string(old), in.Ops)
	if err != nil {
		return stationSave{}, err
	}
	files, err := repo.Files(dir, head)
	if err != nil {
		return stationSave{}, err
	}
	res := stations.Check(text, files)
	for _, p := range res.Problems {
		if p.Level == stations.Error {
			return stationSave{}, fmt.Errorf("the station file would no longer be valid: %s", p.Msg)
		}
	}
	// Only the warnings this edit brings in: a pattern that now overlaps another station, say.
	had := map[string]bool{}
	for _, p := range stations.Check(string(old), files).Problems {
		had[p.Msg] = true
	}
	out := stationSave{File: filepath.ToSlash(file), Diff: lineDiff(string(old), text, 2), Tracked: tracked(dir, file), old: string(old)}
	for _, p := range res.Problems {
		if p.Level == stations.Warning && !had[p.Msg] {
			out.Warnings = append(out.Warnings, p.Msg)
		}
	}
	if dry {
		return out, nil
	}
	if _, err := os.Stat(path + ".orig"); err != nil {
		_ = os.WriteFile(path+".orig", old, 0o644) // the file as it was before the first edit
	}
	return out, writeAtomic(path, text)
}

func writeAtomic(path, text string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// tracked says whether git tracks file in the working tree of dir.
func tracked(dir, file string) bool {
	_, err := repo.Git(dir, "ls-files", "--error-unmatch", "--", file)
	return err == nil
}

// lineDiff gives the lines that differ between a and b, with ctx lines of
// context around each change. Station files are small, so a plain LCS is fine.
func lineDiff(a, b string, ctx int) []diffLine {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	n, m := len(x), len(y)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if x[i] == y[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var all []diffLine
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && x[i] == y[j]:
			all = append(all, diffLine{" ", x[i]})
			i, j = i+1, j+1
		case i < n && (j == m || lcs[i+1][j] >= lcs[i][j+1]):
			all = append(all, diffLine{"-", x[i]}) // the old line first, then what replaces it
			i++
		default:
			all = append(all, diffLine{"+", y[j]})
			j++
		}
	}
	keep := make([]bool, len(all))
	for k, d := range all {
		if d.Op == " " {
			continue
		}
		for q := max(0, k-ctx); q <= min(len(all)-1, k+ctx); q++ {
			keep[q] = true
		}
	}
	var out []diffLine
	gap := false
	for k, d := range all {
		if !keep[k] {
			gap = true
			continue
		}
		if gap && len(out) > 0 {
			out = append(out, diffLine{" ", "…"})
		}
		gap = false
		out = append(out, d)
	}
	return out
}
