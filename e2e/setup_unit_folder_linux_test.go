//go:build e2e

package e2e_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestSetupRefusesAnUnreadUnitFolderBeforeTheSignIn(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", fakeServiceDir)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	err := errors.Join(
		buildErr, rootErr,
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash,
		serviceSwitch+"="+binDir+"/"+serviceName,
		"FAKESYSTEMCTL_UNIT_PATH=/srv/manager/systemd/user",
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

	account, accountErr := root.ReadFile(accountPath)

	if setupErr == nil {
		t.Fatalf("setup succeeded with a unit folder that the manager does not read:\n%s", output)
	}

	if !strings.Contains(string(output), "does not read the unit folder") {
		t.Fatalf("setup did not name the unit folder:\n%s", output)
	}

	if strings.Contains(string(output), "▀") ||
		strings.Contains(string(output), "Link Desktop Device") {
		t.Fatalf("setup showed a QR code:\n%s", output)
	}

	if walkErr != nil || len(files) != 1 || files[0] != accountPath ||
		accountErr != nil || string(account) != twoStepOn {
		t.Fatalf("files in the home folder = %v, %v, account %q, %v; want only the account "+
			"that is not signed in", files, walkErr, account, accountErr)
	}
}
