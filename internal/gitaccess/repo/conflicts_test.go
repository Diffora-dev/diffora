package repo

import (
	"reflect"
	"testing"
)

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
