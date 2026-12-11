package server

import (
	"os/exec"
	"testing"
)

// Copies of the command tests' git helpers, so this package's tests need nothing from package main.

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}
