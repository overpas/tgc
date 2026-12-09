//go:build e2e

package e2e_test

import (
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSetupWithoutTheClaudeCommandReportsThatPromptsAreOffAndSucceeds(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, buildErr := build.CombinedOutput()
	home := filepath.Join("/tmp", "tgc"+rand.Text()[:8])
	homeErr := os.Mkdir(home, 0o700)

	err := errors.Join(buildErr, homeErr)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })

	root, rootErr := os.OpenRoot(home)

	err = errors.Join(
		rootErr, root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = slices.Concat(os.Environ(), []string{
		"HOME=" + home, appEnvID, appEnvHash, "PATH=" + binDir + ":/usr/bin:/bin",
	})
	setup.Stdin = strings.NewReader("hunter2\n")

	output, setupErr := setup.CombinedOutput()

	if setupErr != nil || !strings.Contains(string(output), "Prompts from Telegram are off.") {
		t.Fatalf("setup error = %v, want success with the prompts-off line\n%s", setupErr, output)
	}
}
