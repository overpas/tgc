//go:build e2e

package e2e_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	settingsVerb = "settings"
	keepDaysName = "keep-days"
)

const (
	keepThirty        = "keep-days: 30\n"
	foldersKeepThirty = "folders: 10\nkeep-days: 30\n"
	listKeepThirty    = "folders: 10\nkeep-days: 30\nopen-at-desk: terminal\n" +
		"readable-titles: on\nvoice-answers: off\n"
)

func TestSettingsCommandListsChangesAndRefusesOnTheMac(t *testing.T) {
	t.Parallel()

	binary := filepath.Join(t.TempDir(), "tgc")

	build := exec.CommandContext(t.Context(), "go", "build")
	build.Args = append(build.Args, "-o", binary, "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}

	settingsPath := tgcFolderPath + "/settings"

	tests := []struct {
		name     string
		args     []string
		wantOut  string
		wantFail bool
		wantFile string
	}{
		{
			name: "list in an empty home", args: []string{settingsVerb},
			wantOut: "folders: 10\nkeep-days: 14\nopen-at-desk: terminal\n" +
				"readable-titles: on\nvoice-answers: off\n",
			wantFail: false, wantFile: "",
		},
		{
			name: "change keep-days", args: []string{settingsVerb, keepDaysName, "30"},
			wantOut: keepThirty, wantFail: false, wantFile: keepThirty,
		},
		{
			name: "list after the change", args: []string{settingsVerb},
			wantOut: listKeepThirty, wantFail: false, wantFile: keepThirty,
		},
		{
			name: "bad value", args: []string{settingsVerb, keepDaysName, "400"},
			wantOut:  `keep-days must be a whole number from 1 to 365, or never, not "400"`,
			wantFail: true, wantFile: keepThirty,
		},
		{
			name: "unknown name", args: []string{settingsVerb, "nope", "1"},
			wantOut:  "folders, keep-days, open-at-desk, readable-titles, voice-answers",
			wantFail: true, wantFile: keepThirty,
		},
		{
			name: "one word after the verb", args: []string{settingsVerb, keepDaysName},
			wantOut: "tgc settings <name> <value>", wantFail: true, wantFile: keepThirty,
		},
		{
			name: "unknown verb names settings", args: []string{"nope"},
			wantOut: settingsVerb, wantFail: true, wantFile: keepThirty,
		},
	}

	for _, test := range tests {
		command := new(exec.Cmd)
		command.Path = binary
		command.Args = append([]string{binary}, test.args...)

		command.Env = append(os.Environ(), "HOME="+home)

		output, runErr := command.CombinedOutput()

		if (runErr != nil) != test.wantFail || !strings.Contains(string(output), test.wantOut) {
			t.Fatalf("%s: tgc %v = %q, %v, want failure %v and %q",
				test.name, test.args, output, runErr, test.wantFail, test.wantOut)
		}

		if !test.wantFail && string(output) != test.wantOut {
			t.Fatalf("%s: output = %q, want %q", test.name, output, test.wantOut)
		}

		file, readErr := root.ReadFile(settingsPath)
		if test.wantFile == "" {
			if !os.IsNotExist(readErr) {
				t.Fatalf("%s: settings file exists after a list, want none", test.name)
			}

			continue
		}

		if readErr != nil || string(file) != test.wantFile {
			t.Fatalf("%s: file = %q, %v, want %q", test.name, file, readErr, test.wantFile)
		}
	}
}
