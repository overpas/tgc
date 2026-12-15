//go:build e2e

package e2e_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupRefusesWithNoSecretStore(t *testing.T) {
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

	setup.Env = append(
		os.Environ(), "HOME="+home, "TGC_API_ID=12345", "TGC_API_HASH=abcdef",
		"TGC_STANDIN_NO_SECRET_STORE=1",
	)
	setup.Stdin = strings.NewReader("hunter2\n")

	output, setupErr := setup.CombinedOutput()

	var files []string

	walkErr := fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files = append(files, path)
		}

		return err
	})

	if setupErr == nil {
		t.Fatalf("setup succeeded with no secret store:\n%s", output)
	}

	if !strings.Contains(string(output), "needs the secret store of a desktop") ||
		!strings.Contains(string(output), "GNOME Keyring or KWallet") {
		t.Fatalf("setup did not name the secret store:\n%s", output)
	}

	if strings.Contains(string(output), "▀") ||
		strings.Contains(string(output), "Link Desktop Device") {
		t.Fatalf("setup showed a QR code:\n%s", output)
	}

	if walkErr != nil || len(files) != 1 || files[0] != accountPath {
		t.Fatalf("files in the home folder = %v, %v; want only %s", files, walkErr, accountPath)
	}
}
