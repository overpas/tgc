//go:build e2e

package e2e_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSignOutTakesTheAppIdFromTheAgentFile(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", "./fakelaunchctl",
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/fakelaunchctl", binDir+"/launchctl"),
		os.Mkdir(project, 0o750),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
		root.MkdirAll(".claude/projects/p", 0o750),
		root.WriteFile(
			".claude/projects/p/a.jsonl", []byte(strings.Replace(recordLine, "%s", project, 1)), 0o600,
		),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	t.Cleanup(func() { _ = os.RemoveAll(project) })

	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	target := "gui/" + strconv.Itoa(os.Getuid()) + "/" + launchLabel

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"TGC_STANDIN_LAUNCHCTL="+binDir+"/launchctl", "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	t.Cleanup(func() {
		bootout := new(exec.Cmd)
		bootout.Path = binDir + "/launchctl"
		bootout.Args = []string{bootout.Path, verbBootout, target}
		bootout.Env = env

		_ = bootout.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/launchctl"
			probe.Args = []string{probe.Path, verbPrint, target}
			probe.Env = env

			if probe.Run() != nil {
				return
			}

			time.Sleep(100 * time.Millisecond)
		}
	})

	setup := new(exec.Cmd)
	setup.Path = binDir + "/tgc"
	setup.Args = []string{setup.Path, setupVerb}
	setup.Env = env
	setup.Stdin = strings.NewReader("hunter2\n")

	setupOutput, setupErr := setup.CombinedOutput()
	if setupErr != nil {
		t.Fatalf("setup failed: %v\n%s", setupErr, setupOutput)
	}

	before := new(exec.Cmd)
	before.Path = binDir + "/launchctl"
	before.Args = []string{before.Path, verbPrint, target}
	before.Env = env

	beforeOutput, beforeErr := before.CombinedOutput()

	signout := new(exec.Cmd)
	signout.Path = binDir + "/tgc"
	signout.Args = []string{signout.Path, signoutVerb}
	signout.Env = slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		return strings.HasPrefix(entry, "TGC_API_ID=") || strings.HasPrefix(entry, "TGC_API_HASH=")
	})

	signoutOutput, signoutErr := signout.CombinedOutput()

	after := new(exec.Cmd)
	after.Path = binDir + "/launchctl"
	after.Args = []string{after.Path, verbPrint, target}
	after.Env = env

	exitCode := 0

	exit, isExit := errors.AsType[*exec.ExitError](after.Run())
	if isExit {
		exitCode = exit.ExitCode()
	}

	data, docErr := root.ReadFile(accountPath)
	_, agentErr := root.Stat(agentPath)
	_, tokenErr := root.Stat(botKeychainPath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	got := []any{
		beforeErr, signoutErr, docErr, jsonErr, exitCode, doc.SignedIn,
		strings.Contains(string(beforeOutput), "state = running"),
		errors.Is(agentErr, os.ErrNotExist), errors.Is(tokenErr, os.ErrNotExist),
		strings.Contains(string(signoutOutput), "Signed out."),
		strings.Contains(string(signoutOutput), "tgc no longer starts at login"),
		strings.Contains(string(signoutOutput), "Run tgc setup to sign in again."),
	}

	want := []any{nil, nil, nil, nil, 113, false, true, true, true, true, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nsignout:\n%s", got, want, signoutOutput)
	}
}
