//go:build e2e

package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

const availableMessage = "tgc 0.2.0 is available. Run tgc update at the Mac."

func TestTgcInTheBackgroundTellsAboutANewVersionOnceAndStatusNamesIt(t *testing.T) {
	t.Parallel()

	binDir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "standin")
	build.Args = append(
		build.Args, "-ldflags", oldBuildFlag, "-o", binDir+"/",
		"../cmd/tgc", "./fakeclaude", "./fakelaunchctl",
	)

	built, buildErr := build.CombinedOutput()
	home := t.TempDir()
	root, rootErr := os.OpenRoot(home)

	err := errors.Join(
		buildErr, rootErr,
		os.Rename(binDir+"/fakeclaude", binDir+"/claude"),
		os.Rename(binDir+"/fakelaunchctl", binDir+"/launchctl"),
		root.MkdirAll(".tgc-standin", 0o750),
		root.WriteFile(accountPath, []byte(twoStepOn), 0o600),
	)
	if err != nil {
		t.Fatalf("prepare failed: %v\n%s", err, built)
	}

	releases := newFakeReleases(t, newTag, []byte("new"), false)
	bot := newFakeBotAPI()

	t.Cleanup(bot.Close)

	target := "gui/" + strconv.Itoa(os.Getuid()) + "/" + launchLabel

	env := append(
		os.Environ(), "HOME="+home, appEnvID, appEnvHash, "TGC_STANDIN_BOT_API="+bot.URL(),
		"TGC_STANDIN_LAUNCHCTL="+binDir+"/launchctl", "PATH="+binDir+":"+os.Getenv("PATH"),
		"FAKECLAUDE_LOG="+filepath.Join(home, "claude.log"),
		"TGC_STANDIN_RELEASES="+releases.Base(),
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

	bot.WaitCall(t, methodSend, func(call fakeCall) bool {
		return call.Chat() == mainChat && call.Text() == availableMessage
	})

	status := new(exec.Cmd)
	status.Path = binDir + "/tgc"
	status.Args = []string{status.Path, verbStatus}
	status.Env = env

	statusOutput, statusErr := status.CombinedOutput()

	start := new(exec.Cmd)
	start.Path = binDir + "/tgc"
	start.Args = []string{start.Path, verbStart}
	start.Env = env

	startOutput, startErr := start.CombinedOutput()

	for range 100 {
		if releases.LatestCalls() >= 2 {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	time.Sleep(time.Second)

	sent := 0

	for _, call := range bot.Calls(methodSend) {
		if call.Text() == availableMessage {
			sent++
		}
	}

	got := []any{
		statusErr, startErr, sent, releases.LatestCalls() >= 2,
		strings.Contains(string(statusOutput), "tgc 0.2.0 is available. Run tgc update."),
	}

	want := []any{nil, nil, 1, true, true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v\nstatus:\n%s\nstart:\n%s", got, want, statusOutput, startOutput)
	}
}
