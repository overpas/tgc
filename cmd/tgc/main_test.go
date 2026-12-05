package main

import "testing"

func TestVersionLine(t *testing.T) {
	t.Parallel()

	got := versionLine()

	if want := "tgc dev"; got != want {
		t.Fatalf("versionLine() = %q, want %q", got, want)
	}
}
