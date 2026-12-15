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

func TestFailedSignOutKeepsTheAgentFileForASecondSignOut(t *testing.T) {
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

	noApp := func(entry string) bool {
		return strings.HasPrefix(entry, "TGC_API_ID=") || strings.HasPrefix(entry, "TGC_API_HASH=")
	}

	valid, readErr := root.ReadFile(accountPath)
	breakErr := root.WriteFile(accountPath, []byte("not json"), 0o600)

	first := new(exec.Cmd)
	first.Path = binDir + "/tgc"
	first.Args = []string{first.Path, signoutVerb}
	first.Env = slices.DeleteFunc(slices.Clone(env), noApp)

	firstOutput, firstErr := first.CombinedOutput()
	_, keptErr := root.Stat(agentPath)
	mendErr := root.WriteFile(accountPath, valid, 0o600)

	second := new(exec.Cmd)
	second.Path = binDir + "/tgc"
	second.Args = []string{second.Path, signoutVerb}
	second.Env = slices.DeleteFunc(slices.Clone(env), noApp)

	secondOutput, secondErr := second.CombinedOutput()
	_, goneErr := root.Stat(agentPath)
	data, docErr := root.ReadFile(accountPath)

	var doc accountDoc

	jsonErr := json.Unmarshal(data, &doc)

	got := []any{
		readErr, breakErr, firstErr != nil, keptErr, mendErr, secondErr, docErr, jsonErr,
		errors.Is(goneErr, os.ErrNotExist), doc.SignedIn,
	}

	want := []any{nil, nil, true, nil, nil, nil, nil, nil, true, false}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nfirst:\n%s\nsecond:\n%s", got, want, firstOutput, secondOutput)
	}
}
