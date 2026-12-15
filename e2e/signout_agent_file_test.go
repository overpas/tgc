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
	"strings"
	"testing"
	"time"
)

func TestSignOutTakesTheAppIdFromTheAgentFile(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)
	project, absErr := filepath.Abs("tmp-project-" + strings.ToLower(t.Name()))

	err := errors.Join(
		buildErr, rootErr, absErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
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

	target := serviceTarget

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
	)

	t.Cleanup(func() {
		stopService := new(exec.Cmd)
		stopService.Path = binDir + "/" + serviceName
		stopService.Args = []string{stopService.Path, stopVerb, target}
		stopService.Env = env

		_ = stopService.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/" + serviceName
			probe.Args = []string{probe.Path, inspectVerb, target}
			probe.Env = env

			probeOutput, probeErr := probe.CombinedOutput()
			if probeErr != nil || strings.Contains(string(probeOutput), notLoadedText) {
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
	before.Path = binDir + "/" + serviceName
	before.Args = []string{before.Path, inspectVerb, target}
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
	after.Path = binDir + "/" + serviceName
	after.Args = []string{after.Path, inspectVerb, target}
	after.Env = env

	afterOutput, afterErr := after.CombinedOutput()
	exitCode := 0

	exit, isExit := errors.AsType[*exec.ExitError](afterErr)
	if isExit {
		exitCode = exit.ExitCode()
	}

	unloaded := exitCode == notLoadedExit && strings.Contains(string(afterOutput), notLoadedText)

	data, docErr := root.ReadFile(accountPath)
	_, agentErr := root.Stat(agentPath)
	_, tokenErr := root.Stat(botStorePath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	got := []any{
		beforeErr, signoutErr, docErr, jsonErr, unloaded, doc.SignedIn,
		strings.Contains(string(beforeOutput), runningText),
		errors.Is(agentErr, os.ErrNotExist), errors.Is(tokenErr, os.ErrNotExist),
		strings.Contains(string(signoutOutput), "Signed out."),
		strings.Contains(string(signoutOutput), "tgc no longer starts at login"),
		strings.Contains(string(signoutOutput), "Run tgc setup to sign in again."),
	}

	want := []any{nil, nil, nil, nil, true, false, true, true, true, true, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nsignout:\n%s", got, want, signoutOutput)
	}
}
