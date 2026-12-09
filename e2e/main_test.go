//go:build e2e

package e2e_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	os.Exit(runWithFakeClaude(m))
}

func runWithFakeClaude(m *testing.M) int {
	binDir, err := os.MkdirTemp("", "tgc-e2e-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot make the folder of the fake claude:", err)

		return 1
	}

	defer func() { _ = os.RemoveAll(binDir) }()

	build := exec.CommandContext(context.Background(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", filepath.Join(binDir, "claude"), "./fakeclaude")

	built, err := build.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot build the fake claude: %v\n%s", err, built)

		return 1
	}

	err = os.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err == nil {
		err = os.Setenv("FAKECLAUDE_LOG", filepath.Join(binDir, "fakeclaude.log"))
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot set the environment:", err)

		return 1
	}

	return m.Run()
}
