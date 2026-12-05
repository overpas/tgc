package main

import "testing"

func TestVersionLine(t *testing.T) {
	if got, want := versionLine(), "tgc dev"; got != want {
		t.Fatalf("versionLine() = %q, want %q", got, want)
	}
}
