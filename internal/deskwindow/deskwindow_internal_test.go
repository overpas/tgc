package deskwindow

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	ownHome   = "HOME=/h"
	shellPath = "/bin/sh"
)

var errEnded = errors.New("exit status 1")

func TestScriptQuotesTheFolderAndEachArgumentOfTheCommand(t *testing.T) {
	t.Parallel()

	folder := "/work/it's a\nfolder"

	got := scriptText(folder, []string{"/bin/claude", "--resume", "a'b $(x)"})

	want := "#!/bin/sh\nrm -f -- \"$0\"\ncd '/work/it'\\''s a\nfolder' || exit 1\n" +
		"exec '/bin/claude' '--resume' 'a'\\''b $(x)'\n"
	if got != want {
		t.Fatalf("script = %q, want %q", got, want)
	}
}

func TestScriptRunsTheCommandInTheFolderAndDeletesItself(t *testing.T) {
	t.Parallel()

	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	folder = filepath.Join(folder, "it's $(a) \"new\"\nfolder")

	err = os.Mkdir(folder, 0o700)
	if err != nil {
		t.Fatal(err)
	}

	script, err := writeScript(folder, []string{"/bin/pwd"})
	if err != nil {
		t.Fatal(err)
	}

	info, statErr := os.Stat(script)
	run := exec.CommandContext(t.Context(), shellPath)
	run.Args = append(run.Args, script)
	output, runErr := run.Output()
	_, goneErr := os.Stat(script)

	if statErr != nil || info.Mode().Perm() != 0o700 || !strings.HasSuffix(script, ".command") ||
		runErr != nil || string(output) != folder+"\n" || !errors.Is(goneErr, os.ErrNotExist) {
		t.Fatalf("script %s: %v %v, output %q %v, after the run %v", script, info, statErr,
			output, runErr, goneErr)
	}
}

func TestFailedOpeningLeavesNoScript(t *testing.T) {
	t.Parallel()

	var written string

	err := openScript("/work", []string{"/bin/claude"}, func(script string) error {
		written = script

		return errEnded
	})

	_, statErr := os.Stat(written)
	if !errors.Is(err, errEnded) || written == "" || !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("openScript() = %v, script %q: %v, want the failure and no file", err, written, statErr)
	}
}

func TestReasonIsTheLastLineOfTheOutputWithoutTerminalMarks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		output string
		want   string
	}{
		{
			"terminal marks",
			"^D\b\bStarting\r\n\x1b[31mError: update Claude Code.\x1b[0m\r\n\x1b]0;title\x07\r\n\n",
			"Error: update Claude Code",
		},
		{"carriage returns only", "working\rthe app is missing\r", "the app is missing"},
		{"no output", "\x1b[?25h\r\n", "exit status 1"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			err := failureOf([]byte(test.output), errEnded)

			if err.Error() != test.want {
				t.Fatalf("reason = %q, want %q", err, test.want)
			}
		})
	}
}

func TestStartedProgramGetsNoVariableOfTgc(t *testing.T) {
	t.Parallel()

	got := childEnvironment([]string{"TGC_API_HASH=x", ownHome, "TGC_API_ID=1", "PATH=/bin"})

	if want := []string{ownHome, "PATH=/bin"}; !slices.Equal(got, want) {
		t.Fatalf("environment = %q, want %q", got, want)
	}
}
