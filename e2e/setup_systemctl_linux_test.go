//go:build e2e

package e2e_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupEnablesTheUnitAndTurnsOnNoLingering(t *testing.T) {
	t.Parallel()

	binary := filepath.Join(t.TempDir(), "tgc")
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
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

	err = root.MkdirAll(".tgc-standin", 0o750)
	if err != nil {
		t.Fatal(err)
	}

	err = root.WriteFile(accountPath, []byte(twoStepOn), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	setup := new(exec.Cmd)
	setup.Path = binary
	setup.Args = []string{binary, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef")
	setup.Stdin = strings.NewReader("hunter2\n")

	output, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, output)
	}

	calls, callsErr := root.ReadFile(".tgc-standin/systemctl-calls")
	unit, unitErr := root.Stat(agentPath)

	if callsErr != nil || unitErr != nil || unit.Mode().Perm() != 0o600 {
		t.Fatalf("calls = %v, unit = %v, %v, want the recorded calls and a private unit file",
			callsErr, unitErr, unit)
	}

	for _, want := range []string{
		"--user daemon-reload\n", "--user enable " + unitName + "\n", "--user start " + unitName + "\n",
	} {
		if !strings.Contains(string(calls), want) {
			t.Errorf("calls = %q, want %q", calls, want)
		}
	}

	for _, unwanted := range []string{"loginctl", "linger"} {
		if strings.Contains(string(calls), unwanted) || strings.Contains(string(output), unwanted) {
			t.Errorf("setup turned on lingering: %q\n%s", calls, output)
		}
	}
}
