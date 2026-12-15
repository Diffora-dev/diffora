package repo

import (
	"reflect"
	"testing"
)

func TestFindConflictsReadsEveryKind(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "a.txt", "one\ntwo\nthree\n")
	write(t, dir, "gone.txt", "keep\n")
	write(t, dir, "img.bin", "\x00\x01base")
	write(t, dir, "old.txt", "moved\n")
	write(t, dir, "with space.txt", "x\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")

	git(t, dir, "checkout", "-q", "-b", "pr")
	write(t, dir, "a.txt", "one\nPR\nthree\n")
	write(t, dir, "gone.txt", "keep, edited\n")
	write(t, dir, "img.bin", "\x00\x01pr")
	git(t, dir, "mv", "old.txt", "renamed.txt")
	write(t, dir, "same.txt", "from pr\n")
	write(t, dir, "with space.txt", "pr\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "pr")

	git(t, dir, "checkout", "-q", "main")
	write(t, dir, "a.txt", "one\nMAIN\nthree\n")
	git(t, dir, "rm", "-q", "gone.txt", "old.txt")
	write(t, dir, "img.bin", "\x00\x01main")
	write(t, dir, "same.txt", "from main\n")
	write(t, dir, "with space.txt", "main\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "main")

	c, err := FindConflicts(dir, "main", "pr")
	if err != nil || !c.Checked {
		t.Fatalf("FindConflicts: %+v, %v", c, err)
	}
	got := map[string]ConflictFile{}
	for _, f := range c.Files {
		got[f.Path] = f
	}
	wantKinds := map[string]string{
		"a.txt":          "contents",
		"gone.txt":       "modify/delete",
		"img.bin":        "binary",
		"renamed.txt":    "rename/delete",
		"same.txt":       "contents", // git types add/add as contents; only its message text says add/add
		"with space.txt": "contents",
	}
	if len(got) != len(wantKinds) {
		t.Fatalf("files = %+v, want %v", c.Files, wantKinds)
	}
	for p, k := range wantKinds {
		if got[p].Kind != k {
			t.Errorf("%s: kind %q, want %q", p, got[p].Kind, k)
		}
	}
	wantHunks := map[string][]ConflictHunk{
		"a.txt":          {{Ours: []string{"PR"}, Theirs: []string{"MAIN"}}},
		"same.txt":       {{Ours: []string{"from pr"}, Theirs: []string{"from main"}}},
		"with space.txt": {{Ours: []string{"pr"}, Theirs: []string{"main"}}},
	}
	for p, f := range got {
		if !reflect.DeepEqual(f.Hunks, wantHunks[p]) {
			t.Errorf("%s: hunks %+v, want %+v", p, f.Hunks, wantHunks[p])
		}
	}
}

func TestParseConflictHunks(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []ConflictHunk
	}{
		{"no markers", "a\nb\n", nil},
		{"two hunks, lines between ignored",
			"top\n<<<<<<< pr\nours 1\n=======\ntheirs 1\n>>>>>>> main\nmiddle\n<<<<<<< pr\nours 2a\nours 2b\n=======\n>>>>>>> main\nend\n",
			[]ConflictHunk{
				{Ours: []string{"ours 1"}, Theirs: []string{"theirs 1"}},
				{Ours: []string{"ours 2a", "ours 2b"}, Theirs: []string{}},
			}},
		{"one side empty", "<<<<<<< pr\n=======\nonly main\n>>>>>>> main\n",
			[]ConflictHunk{{Ours: []string{}, Theirs: []string{"only main"}}}},
		{"marker-like lines inside a side are content",
			"<<<<<<< pr\n<<<<<<< not a start\n=======\n>>> quoted\n=======\n>>>>>>> main\n",
			[]ConflictHunk{{Ours: []string{"<<<<<<< not a start"}, Theirs: []string{">>> quoted", "======="}}}},
		{"unclosed block is dropped", "<<<<<<< pr\nours\n=======\ntheirs\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseConflictHunks(tc.text); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseConflictHunksReadsCRLFMarkers(t *testing.T) {
	got := parseConflictHunks("a\r\n<<<<<<< pr\r\nPR\r\n=======\r\nMAIN\r\n>>>>>>> main\r\nb\r\n")
	want := []ConflictHunk{{Ours: []string{"PR"}, Theirs: []string{"MAIN"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("hunks = %q, want %q", got, want)
	}
}

func TestParseMergeTreeRejectsOutputItCannotRead(t *testing.T) {
	// tree, one conflicted path, the separator, then a message cut short.
	if _, _, err := parseMergeTree("abc\x00a.go\x00\x001\x00a.go\x00"); err == nil {
		t.Error("parseMergeTree accepted a cut-short message")
	}
}
