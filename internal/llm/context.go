package llm

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
)

const (
	maxTreeFiles  = 300 // list every file up to this many, then summarise folders
	maxKeyFiles   = 25  // key files sent to the model
	maxFileBytes  = 12000
	maxTotalBytes = 150000
)

type keyPattern struct {
	glob string // matched against the file's base name
	max  int
}

var keyPatterns = []keyPattern{
	{"README*", 3}, {"readme*", 3},
	{"build.gradle*", 4}, {"settings.gradle*", 2}, {"pom.xml", 3}, {"package.json", 4},
	{"go.mod", 2}, {"Cargo.toml", 2}, {"pyproject.toml", 2}, {"setup.py", 1}, {"requirements.txt", 1}, {"Gemfile", 1},
	{"Dockerfile", 2}, {"docker-compose*.y*ml", 2},
	{"*.proto", 6}, {"openapi*", 2}, {"swagger*", 2},
	{"main.go", 3}, {"main.py", 2}, {"app.py", 2}, {"manage.py", 1}, {"index.ts", 2}, {"index.js", 2},
	{"server.ts", 2}, {"server.js", 2}, {"*Application.kt", 2}, {"*Application.java", 2},
	{"routes.rb", 1}, {"application.rb", 1},
}

// Tree lists the files, or summarises folders (to depth 3) for big repos.
func Tree(files []string) string {
	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	if len(sorted) <= maxTreeFiles {
		return strings.Join(sorted, "\n")
	}
	counts := map[string]int{}
	for _, f := range sorted {
		parts := strings.Split(f, "/")
		depth := len(parts) - 1
		if depth > 3 {
			depth = 3
		}
		dir := "."
		if depth > 0 {
			dir = strings.Join(parts[:depth], "/")
		}
		counts[dir]++
	}
	dirs := make([]string, 0, len(counts))
	for d := range counts {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	var b strings.Builder
	fmt.Fprintf(&b, "(%d files; folders to depth 3 with their file counts)\n", len(sorted))
	for i, d := range dirs {
		if i >= 400 {
			fmt.Fprintf(&b, "...and %d more folders\n", len(dirs)-i)
			break
		}
		fmt.Fprintf(&b, "%s/ (%d files)\n", d, counts[d])
	}
	return strings.TrimRight(b.String(), "\n")
}

// PickKeyFiles chooses the files most likely to show how the system is put together.
func PickKeyFiles(files []string) []string {
	byDepth := append([]string(nil), files...)
	sort.Slice(byDepth, func(i, j int) bool {
		di, dj := strings.Count(byDepth[i], "/"), strings.Count(byDepth[j], "/")
		if di != dj {
			return di < dj
		}
		return byDepth[i] < byDepth[j]
	})
	used := make([]int, len(keyPatterns))
	var picked []string
	for _, f := range byDepth {
		base := path.Base(f)
		for i, kp := range keyPatterns {
			if used[i] >= kp.max {
				continue
			}
			if ok, _ := path.Match(kp.glob, base); ok {
				used[i]++
				picked = append(picked, f)
				break
			}
		}
		if len(picked) >= maxKeyFiles {
			break
		}
	}
	return picked
}

// promptWithContext is the prompt for a model that cannot explore the repo: when
// the request asks to explore, the file tree and key files are added to it.
func (r Request) promptWithContext() (string, error) {
	if !r.Explore {
		return r.Prompt, nil
	}
	files, err := repo.Files(r.Dir, "HEAD")
	if err != nil {
		return "", err
	}
	repoContext := RepoContext(r.Dir, files)
	r.Log.Block("repo context sent to the API", repoContext)
	return r.Prompt + "\n\n" + repoContext, nil
}

// RepoContext builds the text sent to a model that cannot explore the repo.
func RepoContext(dir string, files []string) string {
	var b strings.Builder
	b.WriteString("## Repository files\n\n```\n" + Tree(files) + "\n```\n\n## Key files\n")
	total := 0
	for _, f := range PickKeyFiles(files) {
		content, err := repo.Show(dir, "HEAD", f)
		if err != nil || strings.ContainsRune(string(content), 0) {
			continue
		}
		s := string(content)
		if len(s) > maxFileBytes {
			s = s[:maxFileBytes] + "\n...[truncated]"
		}
		if total+len(s) > maxTotalBytes {
			break
		}
		total += len(s)
		fmt.Fprintf(&b, "\n### %s\n\n```\n%s\n```\n", f, strings.TrimRight(s, "\n"))
	}
	return b.String()
}
