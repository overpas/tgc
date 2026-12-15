//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStartNamesTheCommandThatTurnsOnTheStartAtLoginAfterSystemdDisablesIt(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-o", binDir+"/", "../cmd/tgc", "./fakeclaude", fakeServiceDir,
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	err := errors.Join(
		buildErr, rootErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/"+fakeServiceName, binDir+"/"+serviceName),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		serviceSwitch+"="+binDir+"/"+serviceName, "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+home+"/claude.log",
	)

	t.Cleanup(func() {
		stop := new(exec.Cmd)
		stop.Path = binDir + "/" + serviceName
		stop.Args = []string{stop.Path, stopVerb, serviceTarget}
		stop.Env = env

		_ = stop.Run()

		for range 100 {
			probe := new(exec.Cmd)
			probe.Path = binDir + "/" + serviceName
			probe.Args = []string{probe.Path, inspectVerb, serviceTarget}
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

	disable := new(exec.Cmd)
	disable.Path = binDir + "/" + serviceName
	disable.Args = []string{disable.Path, "disable", serviceTarget}
	disable.Env = env

	disableOutput, disableErr := disable.CombinedOutput()

	start := new(exec.Cmd)
	start.Path = binDir + "/tgc"
	start.Args = []string{start.Path, verbStart}
	start.Env = env

	startOutput, startErr := start.CombinedOutput()

	probe := new(exec.Cmd)
	probe.Path = binDir + "/" + serviceName
	probe.Args = []string{probe.Path, inspectVerb, serviceTarget}
	probe.Env = env

	probeOutput, probeErr := probe.CombinedOutput()

	got := []any{
		disableErr, startErr != nil,
		strings.Contains(string(startOutput), "systemctl --user enable "+unitName),
		strings.Contains(string(startOutput), "tgc runs in the background"),
		probeErr, strings.Contains(string(probeOutput), runningText),
	}

	want := []any{nil, true, true, false, nil, false}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v: a start that names how to turn the start at login on "+
			"and leaves tgc stopped\ndisable:\n%s\nstart:\n%s", got, want, disableOutput, startOutput)
	}
}
