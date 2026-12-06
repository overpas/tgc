//go:build e2e

package e2e_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseBuildHasNoStandin(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	root, err := os.OpenRoot(binDir)
	if err != nil {
		t.Fatal(err)
	}

	binary, err := root.ReadFile("tgc")
	if err != nil {
		t.Fatal(err)
	}

	for _, marker := range []string{"TGC_STANDIN", ".tgc-standin"} {
		if bytes.Contains(binary, []byte(marker)) {
			t.Fatalf("the release binary holds %q", marker)
		}
	}
}

func TestSecretsStayOutOfPlainFiles(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude")

	built, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}

	home := t.TempDir()

	root, err := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err = errors.Join(
		err, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}

	setup.Env = append(os.Environ(), "HOME="+home, appEnvID, appEnvHash)
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, err := setup.CombinedOutput()
	if err != nil {
		t.Fatalf("setup failed: %v\n%s", err, setupOutput)
	}

	data, err := root.ReadFile(accountPath)

	err = errors.Join(err, root.WriteFile(
		accountPath, bytes.ReplaceAll(data, []byte(botLogin), []byte("none")), 0o600,
	))
	if err != nil {
		t.Fatal(err)
	}

	bot := newFakeBotAPI()
	defer bot.Close()

	outFile, err := root.Create("out.txt")
	if err != nil {
		t.Fatal(err)
	}

	tgc := new(exec.Cmd)
	tgc.Path = binDir + "/tgc"
	tgc.Args = []string{tgc.Path}

	tgc.Env = append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"PATH="+binDir+":"+os.Getenv("PATH"), "FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)
	tgc.Stdout = outFile

	err = tgc.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tgc.Process.Kill()
		_ = tgc.Wait()
	}()

	bot.Say(mainChat, 0, ownerID, "/new")

	list := bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return len(call.Buttons()) > 0
	})

	bot.Tap(mainChat, 0, ownerID, 1, list.Buttons()[0][0].Data)

	bot.WaitCall(t, "createForumTopic", func(fakeCall) bool { return true })

	bot.WaitCall(t, "sendMessage", func(call fakeCall) bool {
		return strings.HasPrefix(call.Text(), "Session started: https://t.me/c/")
	})

	var leaks []string

	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || strings.HasPrefix(name, ".tgc-standin/keychain/") {
			return walkErr
		}

		content, readErr := fs.ReadFile(root.FS(), name)
		for _, secret := range []string{botLogin, "standin-session"} {
			if bytes.Contains(content, []byte(secret)) {
				leaks = append(leaks, name)
			}
		}

		if readErr != nil {
			return errors.Join(readErr)
		}

		return nil
	})
	if err != nil || len(leaks) != 0 {
		t.Fatalf("walk = %v, files with a secret: %v", err, leaks)
	}
}
