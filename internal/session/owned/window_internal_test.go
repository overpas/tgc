package owned

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWindowCommandContinuesTheSessionWithTheAbsolutePathOfClaude(t *testing.T) {
	folder := t.TempDir()
	claude := filepath.Join(folder, "claude")

	err := os.Symlink("/bin/sh", claude)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", folder)

	terminal, terminalErr := WindowCommand("abc-1_2", false)
	desktop, desktopErr := WindowCommand("abc-1_2", true)

	if terminalErr != nil || desktopErr != nil ||
		!slices.Equal(terminal, []string{claude, "--resume", "abc-1_2"}) ||
		!slices.Equal(desktop, []string{claude, "--desktop", "--resume", "abc-1_2"}) {
		t.Fatalf("commands = %q %v and %q %v", terminal, terminalErr, desktop, desktopErr)
	}
}

func TestWindowCommandRefusesAnIdThatIsNotASessionId(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"", "-p", "a b", "a;rm", "a'b", "a\nb", "../a"} {
		command, err := WindowCommand(id, false)
		if err == nil {
			t.Fatalf("WindowCommand(%q) = %q, want a refusal", id, command)
		}
	}
}
