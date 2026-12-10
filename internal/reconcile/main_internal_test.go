package reconcile

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const standinLogEnv = "FAKECLAUDE_LOG"

func TestMain(m *testing.M) {
	binDir, err := os.MkdirTemp("", "tgc-reconcile-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot make the folder of the fake claude:", err)
		os.Exit(1)
	}

	build := exec.CommandContext(context.Background(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", filepath.Join(binDir, "claude"), "../../e2e/fakeclaude")

	built, err := build.CombinedOutput()
	if err == nil {
		err = os.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	}

	if err == nil {
		err = os.Setenv(standinLogEnv, filepath.Join(binDir, "fakeclaude.log"))
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot prepare the fake claude: %v\n%s", err, built)

		_ = os.RemoveAll(binDir)

		os.Exit(1)
	}

	code := m.Run()

	_ = os.RemoveAll(binDir)

	os.Exit(code)
}
